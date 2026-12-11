package history

import (
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

// Query selects what Stats computes.
type Query struct {
	Now time.Time
	// Days is the length of the range the views cover (7, 30, 90…), ending
	// today.
	Days int
	// WeekStart is when the plan's weekly window began; WeekModels counts
	// from there regardless of Days.
	WeekStart time.Time
}

// DayStat is the usage of one local calendar day.
type DayStat struct {
	Date time.Time // local midnight
	Cell
	Prompts  int64
	Sessions int
}

// Point is one column of the trend chart: Hours hours starting at Start.
type Point struct {
	Start time.Time
	Hours int
	Cell
	Prompts int64
	ByModel map[string]int64
}

// ModelStat is the usage of one model inside the range.
type ModelStat struct {
	ID string
	Cell
	Sessions int
	Side     int64 // tokens spent by subagents
}

// ProjectStat is the usage of one project (working directory).
type ProjectStat struct {
	Key  string
	Name string
	Path string
	Cell
	Prompts  int64
	Sessions int
	Last     time.Time
	TopModel string
}

// SessionStat is one conversation. Token counts cover the range; Start and
// Last are the real first and last activity.
type SessionStat struct {
	ID      string
	Title   string
	Project string
	Start   time.Time
	Last    time.Time
	// Active is the time actually spent on the session (see fileAgg.Active),
	// as opposed to Last-Start, which for a resumed session can be weeks.
	Active time.Duration
	Cell
	Prompts  int64
	TopModel string
	Side     int64
}

// Stats is every metric the dashboard shows for one Query.
type Stats struct {
	ScannedFiles int
	ScannedAt    time.Time
	ScanDays     int
	Days         int

	// Range totals.
	Total        Cell
	Prompts      int64
	SessionCount int
	ActiveDays   int
	PeakDay      DayStat

	// Daily covers the whole scan window, oldest first; the last element
	// is today.
	Daily    []DayStat
	Series   []Point
	Models   []ModelStat
	Projects []ProjectStat
	Sessions []SessionStat
	// Heat is tokens by weekday (Monday = 0) and hour of day.
	Heat [7][24]int64

	Streak       int
	StreakCapped bool

	// WeekModels maps model id -> tokens since Query.WeekStart.
	WeekModels map[string]int64
	// Hourly is tokens per clock hour over the last 48 hours; the last
	// element is the current hour.
	Hourly [48]int64
}

// Today returns the stats of the current day.
func (s *Stats) Today() DayStat { return s.dayFromEnd(0) }

// Yesterday returns the stats of the previous day.
func (s *Stats) Yesterday() DayStat { return s.dayFromEnd(1) }

func (s *Stats) dayFromEnd(n int) DayStat {
	if i := len(s.Daily) - 1 - n; i >= 0 {
		return s.Daily[i]
	}
	return DayStat{}
}

// SeriesStep is the width in hours of a trend column for a range, chosen so
// every range draws a similar number of columns (28, 30, 45).
func SeriesStep(days int) int {
	switch {
	case days <= 7:
		return 6
	case days <= 31:
		return 24
	default:
		return 48
	}
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// dayIndex counts calendar days from start (a local midnight) to t. Rounding
// absorbs the 23/25-hour days around DST changes.
func dayIndex(start, t time.Time) int {
	return int(math.Round(midnight(t).Sub(start).Hours() / 24))
}

type sessAcc struct {
	SessionStat
	titleRank int
	models    map[string]int64
}

type projAcc struct {
	ProjectStat
	sessions map[string]struct{}
	models   map[string]int64
}

type modelAcc struct {
	ModelStat
	sessions map[string]struct{}
}

// Stats computes the view for q from the aggregates in memory (no I/O).
func (s *Scanner) Stats(q Query) *Stats {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	today := midnight(now)
	days := q.Days
	if days < 1 {
		days = 1
	}
	scan := s.scanDays
	if scan < days {
		scan = days
	}
	rangeStart := today.AddDate(0, 0, -(days - 1))
	dailyStart := today.AddDate(0, 0, -(scan - 1))
	step := SeriesStep(days)

	st := &Stats{
		ScannedFiles: len(s.files),
		ScannedAt:    s.scannedAt,
		ScanDays:     scan,
		Days:         days,
		Daily:        make([]DayStat, scan),
		Series:       make([]Point, (days*24+step-1)/step),
		WeekModels:   map[string]int64{},
	}
	for i := range st.Daily {
		st.Daily[i].Date = dailyStart.AddDate(0, 0, i)
	}
	for i := range st.Series {
		st.Series[i].Start = rangeStart.Add(time.Duration(i*step) * time.Hour)
		st.Series[i].Hours = step
	}
	nowHour := now.Unix() / 3600
	weekStartHour := int64(math.MinInt64)
	if !q.WeekStart.IsZero() {
		weekStartHour = q.WeekStart.Unix() / 3600
	}

	daySessions := make([]map[string]struct{}, scan)
	sessions := map[string]*sessAcc{}
	projects := map[string]*projAcc{}
	models := map[string]*modelAcc{}
	roots := s.projectRoots()

	// seriesIndex maps a local time inside the range to its trend column.
	seriesIndex := func(t time.Time, di int) int {
		i := di * 24 / step
		if step < 24 {
			i += t.Hour() / step
		}
		if i >= len(st.Series) {
			i = len(st.Series) - 1
		}
		return i
	}

	for _, agg := range s.files {
		if len(agg.Buckets) == 0 && len(agg.Prompts) == 0 {
			continue
		}
		proj := roots[agg.Project]

		var sa *sessAcc
		session := func() *sessAcc {
			if sa != nil {
				return sa
			}
			sa = sessions[agg.Session]
			if sa == nil {
				sa = &sessAcc{models: map[string]int64{}}
				sa.ID = agg.Session
				sessions[agg.Session] = sa
			}
			if agg.TitleRank > sa.titleRank {
				sa.Title, sa.titleRank = agg.Title, agg.TitleRank
			}
			if sa.Project == "" {
				sa.Project = proj.name
			}
			if agg.First > 0 {
				if first := time.Unix(agg.First, 0).In(loc); sa.Start.IsZero() || first.Before(sa.Start) {
					sa.Start = first
				}
			}
			if last := time.Unix(agg.Last, 0).In(loc); agg.Last > 0 && last.After(sa.Last) {
				sa.Last = last
			}
			sa.Active += time.Duration(agg.Active) * time.Second
			return sa
		}
		var pa *projAcc
		project := func() *projAcc {
			if pa != nil {
				return pa
			}
			pa = projects[proj.key]
			if pa == nil {
				pa = &projAcc{sessions: map[string]struct{}{}, models: map[string]int64{}}
				pa.Key, pa.Name, pa.Path = proj.key, proj.name, proj.path
				projects[proj.key] = pa
			}
			return pa
		}

		for i := range agg.Buckets {
			b := &agg.Buckets[i]
			t := time.Unix(b.Hour*3600, 0).In(loc)
			total := b.Total()

			if di := dayIndex(dailyStart, t); di >= 0 && di < scan {
				st.Daily[di].Cell.add(b.Cell)
				if daySessions[di] == nil {
					daySessions[di] = map[string]struct{}{}
				}
				daySessions[di][agg.Session] = struct{}{}
			}
			if b.Hour >= weekStartHour {
				st.WeekModels[b.Model] += total
			}
			if ago := nowHour - b.Hour; ago >= 0 && ago < int64(len(st.Hourly)) {
				st.Hourly[int64(len(st.Hourly))-1-ago] += total
			}
			ri := dayIndex(rangeStart, t)
			if ri < 0 || ri >= days {
				continue
			}

			st.Total.add(b.Cell)
			pt := &st.Series[seriesIndex(t, ri)]
			pt.Cell.add(b.Cell)
			if pt.ByModel == nil {
				pt.ByModel = map[string]int64{}
			}
			pt.ByModel[b.Model] += total
			st.Heat[(int(t.Weekday())+6)%7][t.Hour()] += total

			ma := models[b.Model]
			if ma == nil {
				ma = &modelAcc{sessions: map[string]struct{}{}}
				ma.ID = b.Model
				models[b.Model] = ma
			}
			ma.Cell.add(b.Cell)
			ma.sessions[agg.Session] = struct{}{}

			p := project()
			p.Cell.add(b.Cell)
			p.sessions[agg.Session] = struct{}{}
			p.models[b.Model] += total
			if last := time.Unix(agg.Last, 0).In(loc); last.After(p.Last) {
				p.Last = last
			}

			se := session()
			se.Cell.add(b.Cell)
			se.models[b.Model] += total
			if b.Side {
				ma.Side += total
				se.Side += total
			}
		}

		for _, pc := range agg.Prompts {
			t := time.Unix(pc.Hour*3600, 0).In(loc)
			if di := dayIndex(dailyStart, t); di >= 0 && di < scan {
				st.Daily[di].Prompts += pc.N
			}
			ri := dayIndex(rangeStart, t)
			if ri < 0 || ri >= days {
				continue
			}
			st.Prompts += pc.N
			st.Series[seriesIndex(t, ri)].Prompts += pc.N
			project().Prompts += pc.N
			session().Prompts += pc.N
		}
	}

	for i := range st.Daily {
		st.Daily[i].Sessions = len(daySessions[i])
	}
	for _, d := range st.Daily[scan-days:] {
		if d.Total() > 0 {
			st.ActiveDays++
			if d.Total() > st.PeakDay.Total() {
				st.PeakDay = d
			}
		}
	}

	for _, ma := range models {
		ma.Sessions = len(ma.sessions)
		st.Models = append(st.Models, ma.ModelStat)
	}
	sort.Slice(st.Models, func(i, j int) bool {
		if a, b := st.Models[i].Total(), st.Models[j].Total(); a != b {
			return a > b
		}
		return st.Models[i].ID < st.Models[j].ID
	})

	for _, pa := range projects {
		pa.Sessions = len(pa.sessions)
		pa.TopModel = topKey(pa.models)
		st.Projects = append(st.Projects, pa.ProjectStat)
	}
	sort.Slice(st.Projects, func(i, j int) bool {
		if a, b := st.Projects[i].Total(), st.Projects[j].Total(); a != b {
			return a > b
		}
		return st.Projects[i].Key < st.Projects[j].Key
	})

	for _, sa := range sessions {
		// Subagents work while the main thread waits: their time overlaps it.
		if span := sa.Last.Sub(sa.Start); sa.Active > span {
			sa.Active = span
		}
		if sa.Total() == 0 {
			continue // nothing inside the range
		}
		sa.TopModel = topKey(sa.models)
		st.Sessions = append(st.Sessions, sa.SessionStat)
	}
	sort.Slice(st.Sessions, func(i, j int) bool {
		if a, b := st.Sessions[i].Last, st.Sessions[j].Last; !a.Equal(b) {
			return a.After(b)
		}
		return st.Sessions[i].ID < st.Sessions[j].ID
	})
	st.SessionCount = len(st.Sessions)

	// Streak: consecutive days with usage ending today (or yesterday while
	// today has none yet). It cannot be longer than the scan window.
	i := scan - 1
	if st.Daily[i].Total() == 0 {
		i--
	}
	for ; i >= 0 && st.Daily[i].Total() > 0; i-- {
		st.Streak++
	}
	st.StreakCapped = st.Streak >= scan-1
	return st
}

func topKey(m map[string]int64) string {
	best, bestN := "", int64(-1)
	for k, n := range m {
		if n > bestN || (n == bestN && k < best) {
			best, bestN = k, n
		}
	}
	return best
}

type projectRoot struct{ key, name, path string }

// projectRoots resolves every project folder to the directory it stands
// for. The folder name is a lossy encoding of the path the session started
// in, so the real path comes from the cwd recorded inside the transcripts.
func (s *Scanner) projectRoots() map[string]projectRoot {
	cwds := map[string]string{}
	for _, agg := range s.files {
		if agg.Cwd == "" {
			continue
		}
		cur, ok := cwds[agg.Project]
		// Prefer the cwd the folder was named after; otherwise the shortest
		// one seen (sessions wander into subdirectories, never above).
		switch {
		case !ok:
			cwds[agg.Project] = agg.Cwd
		case encodeDir(cur) == agg.Project:
		case encodeDir(agg.Cwd) == agg.Project || len(agg.Cwd) < len(cur):
			cwds[agg.Project] = agg.Cwd
		}
	}
	home, _ := os.UserHomeDir()
	roots := map[string]projectRoot{}
	for _, agg := range s.files {
		if _, done := roots[agg.Project]; !done {
			roots[agg.Project] = resolveProject(agg.Project, cwds[agg.Project], home)
		}
	}
	return roots
}

// encodeDir mirrors how Claude Code names a project folder after a path.
func encodeDir(p string) string {
	b := []byte(p)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b[i] = '-'
		}
	}
	return string(b)
}

const scratchName = "Sin proyecto"

// resolveProject turns a project folder and its recorded cwd into a stable
// key, a short display name and the place it lives in.
func resolveProject(folder, cwd, home string) projectRoot {
	if cwd == "" {
		// No cwd on record: make the folder name as readable as possible.
		name := folder
		if h := encodeDir(home); h != "" && strings.HasPrefix(name, h+"-") {
			name = name[len(h)+1:]
		}
		if name == "" {
			name = "Desconocido"
		}
		return projectRoot{key: "folder:" + folder, name: name}
	}
	// Work on a slash-separated copy so the rules do not depend on the OS.
	p := strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/")
	lower := strings.ToLower(p)
	// Chats started without a folder run in throwaway scratch directories:
	// one bucket for all of them.
	if strings.Contains(lower, "/scratch-workspaces/") {
		return projectRoot{key: "scratch", name: scratchName}
	}
	// A git worktree belongs to the repository it was cut from.
	if i := strings.Index(lower, "/.claude/worktrees/"); i > 0 {
		p = p[:i]
	}
	name := p[strings.LastIndex(p, "/")+1:]
	if name == "" {
		name = p
	}
	return projectRoot{key: strings.ToLower(p), name: name, path: displayDir(p, home)}
}

// displayDir is where a project lives, as shown under its name: the folder
// that contains it, written in the path's own style and with the home
// directory shortened to "~". p is slash-separated.
func displayDir(p, home string) string {
	posix := strings.HasPrefix(p, "/")
	dir := ""
	if i := strings.LastIndex(p, "/"); i >= 0 {
		dir = p[:i]
	}
	h := strings.TrimRight(strings.ReplaceAll(home, `\`, "/"), "/")
	switch {
	case h != "" && len(dir) >= len(h) && strings.EqualFold(dir[:len(h)], h) && (len(dir) == len(h) || dir[len(h)] == '/'):
		dir = "~" + dir[len(h):]
	case strings.HasPrefix(dir, "/home/"):
		// A path from WSL or a remote machine: its home is not ours.
		rest := dir[len("/home/"):]
		if i := strings.Index(rest, "/"); i >= 0 {
			dir = "~" + rest[i:]
		} else {
			dir = "~"
		}
	case dir == "" && posix:
		dir = "/"
	case strings.HasSuffix(dir, ":"):
		dir += "/" // a drive root
	}
	if posix {
		return dir
	}
	return strings.ReplaceAll(dir, "/", `\`)
}
