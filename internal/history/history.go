// Package history aggregates the local Claude Code transcripts
// (~/.claude/projects/**/*.jsonl) into the usage metrics the dashboard shows:
// tokens by kind, model, project, session, day and hour.
//
// Every transcript is reduced once to a small per-file aggregate (hour ×
// model buckets). Aggregates are kept in memory and on disk, growing files
// are parsed only from where the previous pass stopped, and any view — a
// 7, 30 or 90 day range — is then computed from the aggregates alone.
package history

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Tokens splits usage by kind, as the API reports it.
type Tokens struct {
	In         int64 // uncached input
	Out        int64 // output (includes thinking)
	CacheWrite int64 // input written to the prompt cache
	CacheRead  int64 // input served from the prompt cache
}

// Total is the sum of every kind.
func (t Tokens) Total() int64 { return t.In + t.Out + t.CacheWrite + t.CacheRead }

func (t *Tokens) add(o Tokens) {
	t.In += o.In
	t.Out += o.Out
	t.CacheWrite += o.CacheWrite
	t.CacheRead += o.CacheRead
}

// Cell is a token count plus the number of API responses behind it.
type Cell struct {
	Tokens
	Msgs int64
}

func (c *Cell) add(o Cell) {
	c.Tokens.add(o.Tokens)
	c.Msgs += o.Msgs
}

// bucket is one hour of one model inside one transcript file.
type bucket struct {
	Hour  int64 // unix time / 3600
	Model string
	Side  bool // subagent (sidechain) traffic
	Cell
}

type hourCount struct {
	Hour int64
	N    int64
}

// fileAgg is everything kept from one transcript. Exported fields are what
// the on-disk cache stores.
type fileAgg struct {
	Size    int64
	ModTime int64 // unix nanoseconds
	Offset  int64 // bytes already parsed (whole lines only)

	Session   string // session id the file belongs to
	Project   string // folder under the projects root
	Cwd       string // working directory recorded in the file
	Title     string
	TitleRank int   // 3 custom title, 2 generated title, 1 first prompt
	First     int64 // unix seconds of the first and last response
	Last      int64
	// Active is the time, in seconds, the session was being worked on: the
	// sum of the gaps between consecutive events shorter than idleCutoff.
	// Tick is the last event accounted for.
	Active int64
	Tick   int64

	Buckets []bucket
	Prompts []hourCount // prompts typed by the user, per hour
	Keys    []uint64    // hashed message ids this file owns (dedup)
	// Dups counts responses skipped because another file already owned them;
	// if that file goes away this one must be read again to claim them.
	Dups int64

	idx  map[bucketKey]int // index into Buckets; rebuilt on demand
	pidx map[int64]int     // index into Prompts
}

type bucketKey struct {
	hour  int64
	model string
	side  bool
}

// Scanner owns the per-file aggregates. Its methods are safe for concurrent
// use.
type Scanner struct {
	mu    sync.Mutex
	files map[string]*fileAgg
	seen  map[uint64]struct{} // cross-file message dedup; keys owned per file

	// Root overrides the transcripts directory (tests); empty means
	// ~/.claude/projects.
	Root string
	// CachePath is where aggregates persist between runs; empty disables it.
	CachePath string

	loaded    bool
	dirty     int
	lastSave  time.Time
	scannedAt time.Time
	scanDays  int
	demo      bool
}

// NewScanner returns an empty scanner.
func NewScanner() *Scanner {
	return &Scanner{files: map[string]*fileAgg{}, seen: map[uint64]struct{}{}}
}

const (
	cacheVersion = 4
	// A transcript line can embed pasted images; anything larger than this
	// is skipped rather than buffered.
	maxLineBytes = 64 << 20
	// Growing files are saved to the disk cache at most this often.
	saveEvery = 5 * time.Minute
)

type diskCache struct {
	Version int
	Files   map[string]*fileAgg
}

func (s *Scanner) root() (string, error) {
	if s.Root != "" {
		return s.Root, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// loadCache restores the aggregates saved by a previous run. A missing,
// corrupt or outdated file just means a full first scan.
func (s *Scanner) loadCache() {
	s.loaded = true
	if s.CachePath == "" {
		return
	}
	f, err := os.Open(s.CachePath)
	if err != nil {
		return
	}
	defer f.Close()
	var dc diskCache
	if err := gob.NewDecoder(bufio.NewReader(f)).Decode(&dc); err != nil || dc.Version != cacheVersion {
		return
	}
	for path, agg := range dc.Files {
		if agg == nil {
			continue
		}
		s.files[path] = agg
		for _, k := range agg.Keys {
			s.seen[k] = struct{}{}
		}
	}
}

func (s *Scanner) saveCache() {
	if s.CachePath == "" || s.demo {
		return
	}
	tmp := s.CachePath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	err = gob.NewEncoder(w).Encode(diskCache{Version: cacheVersion, Files: s.files})
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return
	}
	if os.Rename(tmp, s.CachePath) == nil {
		s.dirty = 0
		s.lastSave = time.Now()
	}
}

// Refresh brings the aggregates up to date with the transcripts modified in
// the last scanDays days and reports how many files had to be (re)parsed.
func (s *Scanner) Refresh(scanDays int) (changed int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.demo {
		return 0, nil
	}
	if !s.loaded {
		s.loadCache()
	}
	root, err := s.root()
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().AddDate(0, 0, -scanDays)

	type found struct {
		path string
		size int64
		mod  int64
	}
	var files []found
	live := map[string]struct{}{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		live[path] = struct{}{}
		files = append(files, found{path, info.Size(), info.ModTime().UnixNano()})
		return nil
	})

	// Drop files that left the window first, so the messages they owned can
	// be claimed by whichever file still holds a copy.
	released := false
	for p, agg := range s.files {
		if _, ok := live[p]; !ok {
			released = released || len(agg.Keys) > 0
			s.evict(p)
			changed++
		}
	}

	for _, f := range files {
		prev := s.files[f.path]
		if prev != nil && prev.Size == f.size && prev.ModTime == f.mod && !(released && prev.Dups > 0) {
			continue // unchanged: the cached aggregate is still valid
		}
		if prev == nil || f.size < prev.Offset || (released && prev.Dups > 0) {
			// New file, one that was rewritten, or one that skipped
			// duplicates whose owner is gone: start over.
			s.evict(f.path)
			prev = &fileAgg{}
			prev.Session, prev.Project = identify(root, f.path)
			s.files[f.path] = prev
		}
		s.parseFrom(f.path, prev)
		prev.Size, prev.ModTime = f.size, f.mod
		changed++
	}

	s.scannedAt = time.Now()
	s.scanDays = scanDays
	s.dirty += changed
	if s.dirty > 0 && (s.lastSave.IsZero() || time.Since(s.lastSave) > saveEvery) {
		s.saveCache()
	}
	return changed, nil
}

// identify derives the session id and project folder from where a
// transcript lives:
//
//	<root>/<project>/<session>.jsonl
//	<root>/<project>/<session>/subagents/agent-<id>.jsonl
func identify(root, path string) (session, project string) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = filepath.Base(path)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	session = strings.TrimSuffix(parts[len(parts)-1], ".jsonl")
	if len(parts) >= 2 {
		project = parts[0]
	}
	if len(parts) >= 4 {
		session = parts[1] // subagent transcripts hang from their parent session
	}
	return session, project
}

// evict removes a cached file and releases its dedup keys so a future parse
// (of this or another file) can claim those messages again.
func (s *Scanner) evict(path string) {
	if prev, ok := s.files[path]; ok {
		for _, k := range prev.Keys {
			delete(s.seen, k)
		}
		delete(s.files, path)
	}
}

type rawLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	RequestID   string `json:"requestId"`
	Cwd         string `json:"cwd"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	TurnOrigin  string `json:"turnOrigin"`
	AiTitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
	Message     struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   struct {
			InputTokens         int64 `json:"input_tokens"`
			OutputTokens        int64 `json:"output_tokens"`
			CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

var (
	assistantMarker = []byte(`"type":"assistant"`)
	usageMarker     = []byte(`"usage"`)
	userMarker      = []byte(`"type":"user"`)
	toolResult      = []byte(`"tool_result"`)
	titleMarker     = []byte(`-title"`)
)

// parseFrom reads the transcript from agg.Offset to its end, folding every
// complete line into agg. Only whole lines advance the offset, so a line the
// CLI is still writing is picked up on the next pass.
func (s *Scanner) parseFrom(path string, agg *fileAgg) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if agg.Offset > 0 {
		if _, err := f.Seek(agg.Offset, io.SeekStart); err != nil {
			return
		}
	}
	// Largest usage already counted per message in this pass: the CLI logs
	// one line per content block and the last one carries the final counts.
	counted := map[uint64]Tokens{}

	r := bufio.NewReaderSize(f, 256<<10)
	var line []byte
	skipping := false
	for {
		chunk, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			agg.Offset += int64(len(chunk))
			if skipping {
				continue
			}
			if len(line)+len(chunk) > maxLineBytes {
				skipping, line = true, line[:0]
				continue
			}
			line = append(line, chunk...)
			continue
		}
		if err != nil {
			// EOF: whatever is left has no newline yet and is not consumed.
			agg.Offset -= int64(len(line))
			return
		}
		agg.Offset += int64(len(chunk))
		if skipping {
			skipping = false
			continue
		}
		full := chunk
		if len(line) > 0 {
			line = append(line, chunk...)
			full = line
		}
		s.parseLine(full, agg, counted)
		line = line[:0]
	}
}

func (s *Scanner) parseLine(line []byte, agg *fileAgg, counted map[uint64]Tokens) {
	switch {
	case bytes.Contains(line, assistantMarker) && bytes.Contains(line, usageMarker):
		var l rawLine
		if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
			return
		}
		s.addResponse(&l, agg, counted)
	case bytes.Contains(line, userMarker) && !bytes.Contains(line, toolResult):
		var l rawLine
		if json.Unmarshal(line, &l) != nil || l.Type != "user" {
			return
		}
		if agg.Cwd == "" {
			agg.Cwd = l.Cwd
		}
		if l.IsSidechain || l.IsMeta || (l.TurnOrigin != "" && l.TurnOrigin != "human") {
			return
		}
		text := promptText(l.Message.Content)
		if text == "" || strings.HasPrefix(text, "<") {
			return // injected wrappers (commands, notifications), not typed prompts
		}
		ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			return
		}
		agg.addPrompt(ts.Unix() / 3600)
		agg.touch(ts.Unix())
		if agg.TitleRank < 1 {
			agg.Title, agg.TitleRank = clip(text, 80), 1
		}
	case bytes.Contains(line, titleMarker):
		var l rawLine
		if json.Unmarshal(line, &l) != nil {
			return
		}
		switch {
		case l.Type == "custom-title" && l.CustomTitle != "":
			agg.Title, agg.TitleRank = clip(l.CustomTitle, 80), 3
		case l.Type == "ai-title" && l.AiTitle != "" && agg.TitleRank <= 2:
			agg.Title, agg.TitleRank = clip(l.AiTitle, 80), 2
		}
	}
}

func (s *Scanner) addResponse(l *rawLine, agg *fileAgg, counted map[uint64]Tokens) {
	u := l.Message.Usage
	tok := Tokens{In: u.InputTokens, Out: u.OutputTokens, CacheWrite: u.CacheCreationTokens, CacheRead: u.CacheReadTokens}
	if tok.Total() == 0 || l.Message.Model == "" || strings.HasPrefix(l.Message.Model, "<") {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		return
	}
	if agg.Cwd == "" {
		agg.Cwd = l.Cwd
	}

	add := Cell{Tokens: tok, Msgs: 1}
	if l.Message.ID != "" {
		key := hashKey(l.Message.ID, l.RequestID)
		if prev, mine := counted[key]; mine {
			// Another block of a message already counted: add what grew.
			add = Cell{Tokens: Tokens{
				In:         grow(tok.In, prev.In),
				Out:        grow(tok.Out, prev.Out),
				CacheWrite: grow(tok.CacheWrite, prev.CacheWrite),
				CacheRead:  grow(tok.CacheRead, prev.CacheRead),
			}}
			if add.Total() == 0 {
				return
			}
			prev.add(add.Tokens)
			counted[key] = prev
		} else {
			// The same response can be logged in several transcripts
			// (resumed sessions); the first file to see it owns it.
			if _, dup := s.seen[key]; dup {
				agg.Dups++
				return
			}
			s.seen[key] = struct{}{}
			agg.Keys = append(agg.Keys, key)
			counted[key] = tok
		}
	}

	sec := ts.Unix()
	agg.touch(sec)
	if agg.First == 0 || sec < agg.First {
		agg.First = sec
	}
	if sec > agg.Last {
		agg.Last = sec
	}
	agg.addCell(bucketKey{sec / 3600, l.Message.Model, l.IsSidechain}, add)
}

// idleCutoff is the longest silence, in seconds, that still counts as working
// on a session; a longer one is time spent away from it.
const idleCutoff = 5 * 60

// touch accounts the time since the previous event of the transcript as
// active, unless the gap is long enough to be a pause. A session resumed
// over several days thus reports the hours put into it, not its age.
func (a *fileAgg) touch(sec int64) {
	if gap := sec - a.Tick; a.Tick != 0 && gap > 0 && gap <= idleCutoff {
		a.Active += gap
	}
	if sec > a.Tick {
		a.Tick = sec
	}
}

func grow(now, before int64) int64 {
	if now > before {
		return now - before
	}
	return 0
}

func hashKey(id, req string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(req))
	return h.Sum64()
}

func (a *fileAgg) addCell(k bucketKey, c Cell) {
	if a.idx == nil {
		a.idx = make(map[bucketKey]int, len(a.Buckets))
		for i := range a.Buckets {
			b := &a.Buckets[i]
			a.idx[bucketKey{b.Hour, b.Model, b.Side}] = i
		}
	}
	i, ok := a.idx[k]
	if !ok {
		i = len(a.Buckets)
		a.Buckets = append(a.Buckets, bucket{Hour: k.hour, Model: k.model, Side: k.side})
		a.idx[k] = i
	}
	a.Buckets[i].Cell.add(c)
}

func (a *fileAgg) addPrompt(hour int64) {
	if a.pidx == nil {
		a.pidx = make(map[int64]int, len(a.Prompts))
		for i := range a.Prompts {
			a.pidx[a.Prompts[i].Hour] = i
		}
	}
	i, ok := a.pidx[hour]
	if !ok {
		i = len(a.Prompts)
		a.Prompts = append(a.Prompts, hourCount{Hour: hour})
		a.pidx[hour] = i
	}
	a.Prompts[i].N++
}

// promptText extracts what the user typed from a message content, which is
// either a plain string or a list of blocks.
func promptText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return ""
		}
		return strings.TrimSpace(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			return strings.TrimSpace(b.Text)
		}
	}
	return ""
}

// clip collapses whitespace and cuts s to at most n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}
