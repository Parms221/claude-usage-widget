# Compila el widget como aplicación de ventana (sin consola).
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

# El manifiesto (app.manifest) viaja dentro del exe a través de
# rsrc_windows_amd64.syso; sin él Windows no compone la pastilla del taskbar.
# Si se editó el manifiesto y no se regeneró el objeto, se corta aquí.
go run ./tools/mkmanifest -check
if (-not $?) { throw "rsrc_windows_amd64.syso desactualizado: ejecuta 'go run ./tools/mkmanifest'" }

# -unsafeptr=false: los callbacks Win32 (wndproc) y las llamadas COM de
# Direct2D convierten uintptr->unsafe.Pointer sobre punteros provistos por el
# SO; es el patrón estándar y vet lo marca como falso positivo.
go vet -unsafeptr=false ./...
if (-not $?) { throw "go vet falló" }

go build -ldflags "-H windowsgui -s -w" -o ClaudeUsageWidget.exe .
if (-not $?) { throw "go build falló" }

Write-Host "OK -> $PSScriptRoot\ClaudeUsageWidget.exe"
