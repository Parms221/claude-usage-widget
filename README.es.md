<div align="center">

# Claude Usage Widget

**Widget nativo para la barra de tareas de Windows 11 con el uso de tu plan
de Claude — la sesión de 5 horas y los límites semanales viven en la barra,
y un clic abre un dashboard de tu actividad en Claude Code por modelo,
proyecto y sesión.**

[English](README.md)

[![CI](https://github.com/Parms221/claude-usage-widget/actions/workflows/ci.yml/badge.svg)](https://github.com/Parms221/claude-usage-widget/actions/workflows/ci.yml)
[![Security](https://github.com/Parms221/claude-usage-widget/actions/workflows/security.yml/badge.svg)](https://github.com/Parms221/claude-usage-widget/actions/workflows/security.yml)
![Windows 11](https://img.shields.io/badge/Windows%2011-widget-0078D4?logo=windows11&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)
![No CGo](https://img.shields.io/badge/CGo-ninguno-success)
![License](https://img.shields.io/badge/licencia-MIT-green)

<br>

<img src="docs/dashboard-dark.png" width="840" alt="Dashboard, tema oscuro">

Una pastilla que vive *dentro* de la barra de tareas…

<img src="docs/pill-dark.png" width="190" alt="Pastilla en el taskbar">

…y abre un dashboard dibujado de forma nativa con Direct2D.

</div>

---

## Características

- **Pastilla en el taskbar** — spark de Claude, porcentaje de la sesión, una
  mini-barra y cuenta regresiva hasta que se libere la ventana de 5 horas.
  Es una *ventana hija real de la barra* dibujada con transparencia por
  píxel: no tiene fondo propio, así que encaja con la barra bajo cualquier
  tema, color de acento o fondo de pantalla, nunca pelea el z-order con el
  shell y desaparece junto con la barra cuando un juego o un video entra en
  pantalla completa.
- **Dashboard** — seis vistas a un clic:

  | Vista | Qué muestra |
  | --- | --- |
  | **Resumen** | Sesión, semana, tokens y prompts de hoy con mini-gráficos; tendencia de tokens apilada por modelo; cuota por modelo; sesiones recientes |
  | **Límites** | Cada límite del plan (sesión, semana, semana por modelo) con cuánto ha transcurrido de la ventana y adónde llega el ritmo actual; uso por superficie (Claude Code, chats…); tokens por modelo en la semana del plan |
  | **Modelos** | Tendencia y tabla: tokens, cuota, entrada / salida, caché escrita / leída, parte de subagentes |
  | **Proyectos** | Tokens, sesiones, prompts, modelo principal y última actividad por proyecto (los worktrees de git cuentan para su repositorio) |
  | **Sesiones** | Cada conversación: título, proyecto, modelo, tiempo activo, prompts, tokens |
  | **Actividad** | Racha, días activos, día pico, mapa de calor día × hora, calendario, tipos de token |

  con rango de 7 / 30 / 90 días, cifras exactas al pasar el cursor y tema
  claro y oscuro (siguiendo a Windows o fijo).

  <img src="docs/limits-dark.png" width="415" alt="Vista de límites"> <img src="docs/activity-light.png" width="415" alt="Vista de actividad, tema claro">
  <img src="docs/models-light.png" width="415" alt="Vista de modelos, tema claro"> <img src="docs/sessions-dark.png" width="415" alt="Vista de sesiones">

- **Dibujado nativo** — ventanas Win32 pintadas con Direct2D y DirectWrite,
  llamados desde Go puro. Sin WebView2, sin procesos de navegador, sin HTML.
- **Números oficiales** — los límites vienen del mismo endpoint OAuth que
  lee `/usage` de Claude Code. Todo lo demás se agrega de tus transcripts
  locales de Claude Code (incremental, con deduplicación).
- **Manejo respetuoso del token** — un token expirado se renueva invocando
  el CLI oficial (`claude -p .`), nunca llamando al endpoint de refresh
  directamente, así tu sesión de Claude Code jamás se invalida.
- **Autostart confiable** — "Iniciar con Windows" registra una Tarea
  Programada por usuario con 10 s de retraso (la clave `Run` del registro es
  saltada silenciosamente por SmartScreen para ejecutables sin firmar).
- Un solo ejecutable de ~7 MB. Go puro, **cero CGo**, sin frameworks ni
  runtime que instalar; la única dependencia es `golang.org/x/sys`.

## Cómo funciona

| Dato | Fuente |
| --- | --- |
| Utilización de sesión (5 h) y semanal, límites semanales por modelo, uso por superficie, resets | `GET https://api.anthropic.com/api/oauth/usage`, autenticado con tu token OAuth local de Claude Code |
| Token OAuth, tier del plan (`Max · 5x`, …) | `%USERPROFILE%\.claude\.credentials.json` (lo escribe Claude Code) |
| Tokens por modelo, proyecto, sesión, día y hora; prompts; racha | Transcripts `%USERPROFILE%\.claude\projects\**\*.jsonl`, deduplicados por `message.id + requestId` |

El endpoint se consulta cada 5 minutos (configurable) con backoff automático
ante rate limiting. Los transcripts se leen de forma incremental — solo los
bytes añadidos desde la pasada anterior — cada 30 segundos mientras el
dashboard está abierto y cada 5 minutos si no; los agregados se guardan en
una caché pequeña para que un reinicio no lo lea todo otra vez. Todo corre
localmente; no se envía nada a ningún lado salvo la consulta de uso al API
de Anthropic.

## Requisitos

- Windows 11.
- [Go](https://go.dev/dl/) ≥ 1.26 para compilar.
- [Claude Code](https://claude.com/claude-code) con sesión iniciada
  (`claude login`) — plan Pro, Max, Team o Enterprise.

## Compilar y ejecutar

```powershell
git clone https://github.com/Parms221/claude-usage-widget.git
cd claude-usage-widget
.\build.ps1          # revisa el manifiesto + go vet + go build (ventana, sin consola)
.\ClaudeUsageWidget.exe
```

| Flag | Efecto |
| --- | --- |
| `-debug` | Log detallado |
| `-demo` | Datos inventados: sin red y sin leer transcripts. Para probarlo y para capturas |
| `-offline` | Tu historial local real, sin llamar nunca al endpoint de uso |
| `-id nombre` | Ejecuta una segunda copia junto a la instalada (bloqueo de instancia, ventana y log propios; nunca escribe la config) |
| `-margin N`, `-theme t`, `-open Vista`, `-scale F` | Ayudas de desarrollo: sustituyen `marginX` o el tema en una ejecución, abren el dashboard en una vista al arrancar, fuerzan la escala de la interfaz |

El ejecutable lleva `app.manifest` (compatibilidad con Windows 8+ y DPI) a
través del `rsrc_windows_amd64.syso` versionado. Tras editar el manifiesto,
regenéralo con `go run ./tools/mkmanifest`.

## Uso

- **Clic en la pastilla** abre el dashboard; clic en cualquier otro lado,
  `Esc` o clic en la pastilla de nuevo lo cierran.
- **Fijar** (arriba a la derecha) lo mantiene abierto al perder el foco y
  permite arrastrarlo por su barra superior.
- **Barra lateral** — las seis vistas y, en *Ajustes*: tema (Automático →
  Claro → Oscuro), iniciar con Windows, abrir la página de uso de claude.ai,
  salir.
- **7 d / 30 d / 90 d** cambia el rango de todas las vistas salvo *Límites*.
- **Actualizar** (o `F5`) pide una lectura nueva y relee los transcripts; el
  enfriamiento del endpoint se sigue respetando.
- Pasa el cursor por los gráficos para ver cifras exactas; la rueda desplaza
  las tablas.

## Configuración

`%APPDATA%\ClaudeUsageWidget\config.json` (se crea al primer arranque):

| Campo | Default | Descripción |
| --- | --- | --- |
| `theme` | `auto` | `auto` sigue a Windows; `dark` / `light` lo fijan |
| `overlayTaskbar` | `true` | Pastilla integrada en el taskbar; `false` la hace flotar sobre el área de trabajo |
| `marginX` | `16` | Separación izquierda en px lógicos |
| `pollSeconds` | `300` | Intervalo de consulta del endpoint (mínimo 120 s: el endpoint limita con dureza) |
| `scanDays` | `90` | Hasta dónde se leen los transcripts hacia atrás, 8–365 (acota el calendario y la racha) |
| `rangeDays` | `30` | Rango que muestra el dashboard: `7`, `30` o `90` (lo escribe su selector) |
| `autoRefreshCli` | `true` | Permite `claude -p .` para renovar token expirado |
| `planLabel` | — | Sobrescribe la etiqueta del plan bajo el título |

Junto a él viven `widget.log` (se añade entre ejecuciones y rota a
`widget.log.1` al pasar de 512 KB), `usage-cache.json` y `history.cache`
(los agregados de los transcripts; se puede borrar, se reconstruye).

La última lectura correcta se guarda en `usage-cache.json`, así que un arranque en frío muestra números reales (marcados como desactualizados, con la hora de la lectura) aunque el endpoint no responda o esté limitado. Ante un 429 el widget espacia los reintentos 5 → 10 → 20 → 40 → 60 minutos y respeta `Retry-After` cuando el servidor manda uno útil; reintentar antes solo renueva el límite.

## Arquitectura

```
main.go                  wiring: instancia única, poller, bucle del historial, modelo
app.manifest             compatibilidad Windows 8+ (ventanas hijas layered), DPI
tools/mkmanifest         escribe el manifiesto en rsrc_windows_amd64.syso
internal/winutil         Win32 puro: ventanas, superficies DIB, presentación
                         layered, parenting al taskbar, esquinas DWM, tarea
                         programada, tema del SO
internal/d2d             binding mínimo de Direct2D / DirectWrite sobre vtables
                         COM, más el parser de paths SVG para el logo
internal/auth            credenciales de Claude Code + refresh vía CLI
internal/api             cliente del endpoint OAuth de uso (límites, modelos,
                         superficies)
internal/history         agregación incremental de JSONL por hora × modelo ×
                         sesión y las consultas sobre ella (modelos, proyectos…)
internal/vm              view-model tipado y formatos
internal/ui              UI en modo inmediato: canvas, widgets, gráficos, tablas,
                         la pastilla y el dashboard
```

Dos ventanas dibujan a partir del mismo modelo:

- La **pastilla** vive como hija de `Shell_TrayWnd` (`SetParent`): detección
  de pantalla completa, z-order y auto-ocultado vienen gratis. Es una
  *ventana hija layered* presentada con `UpdateLayeredWindow` y alfa
  premultiplicado: solo los glifos son opacos y el taskbar se ve a través
  del resto. Recibe el mouse directamente — sin ventana overlay ni hooks.
- El **dashboard** es un popup top-level normal: topmost mientras está
  abierto, se cierra al perder el foco o con `Esc`, se oculta con `SW_HIDE`.
  Además es dueño del message loop y recibe `TaskbarCreated`, recreando la
  pastilla si Explorer se reinicia.

Notas de implementación (las divertidas):

- Direct2D y DirectWrite se manejan por vtables COM crudas con
  `syscall.SyscallN` — sin CGo y sin librería de bindings. Los cuadros van a
  un `ID2D1DCRenderTarget` enlazado a un DIB de 32 bpp y se rasterizan en
  CPU: son pequeños, solo se dibujan cuando algo cambia, y así el proceso se
  ahorra un dispositivo Direct3D.
- Una ventana que es layered *antes* de hacerse hija del taskbar nunca se
  compone ahí; primero tiene que ser hija y después layered. Y sin la
  entrada `supportedOS` de Windows 8 en el manifiesto el SO rechaza del todo
  las ventanas hijas layered — de ahí `tools/mkmanifest`, que escribe a mano
  el objeto COFF de recursos para que baste un `go build` normal.
- La UI es de modo inmediato: cada cuadro se dibuja a partir del modelo y la
  posición del cursor, registrando sus zonas clicables sobre la marcha. No
  hay árbol de widgets ni más estado retenido que los desplazamientos.
- Los píxeles totalmente transparentes de una ventana layered no reciben el
  mouse, así que la pastilla rellena su rectángulo con alfa 1/255:
  invisible, pero clicable.
- Una sesión retomada durante tres semanas no es una sesión de tres semanas:
  la columna "tiempo activo" suma solo los huecos entre eventos de menos de
  cinco minutos.
- El loader de config tolera BOMs UTF-8, el regalo favorito de PowerShell 5.1.

## Solución de problemas

| Síntoma | Dónde mirar |
| --- | --- |
| La pastilla muestra `—` y el estado dice "Inicia sesión" | Ejecuta `claude login`; el widget lee las credenciales de Claude Code |
| "Límite de consultas · reintento en …" | Rate limit del endpoint (429); el widget espacia los reintentos y se recupera solo |
| No arrancó al iniciar sesión | Programador de tareas → `ClaudeUsageWidget` muestra el último resultado |
| La pastilla no aparece en el taskbar | Vuelve a ejecutar el exe: la copia en marcha reintegra la pastilla y abre el dashboard (además lo revisa sola cada 30 s) |
| Los números se ven raros tras actualizar | Borra `history.cache`; los transcripts se leen de nuevo |
| Cualquier otra cosa | `%APPDATA%\ClaudeUsageWidget\widget.log`, o ejecuta con `-debug` |

## Créditos

- Enfoque de monitoreo inspirado en
  [Claude-Code-Usage-Monitor](https://github.com/CodeZeno/Claude-Code-Usage-Monitor).
- Path del spark de [Simple Icons](https://simpleicons.org/); iconos de la
  interfaz de Segoe Fluent Icons, la fuente del sistema.

## Descargo

Herramienta **no oficial**, hecha por la comunidad. No está afiliada,
respaldada ni patrocinada por Anthropic. "Claude" y el logo spark de Claude
son marcas de Anthropic, PBC, usadas aquí únicamente para identificar el
servicio que el widget reporta.

## Licencia

[MIT](LICENSE)
