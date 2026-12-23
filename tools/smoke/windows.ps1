# Installs the packaged Tokenbit and starts it with the logs of a developer who does not exist, and
# checks that it reads them, answers in a terminal and leaves nothing behind.
#   tools/smoke/windows.ps1 <installer> <version> <folder for the pictures>
# It takes pictures of the whole screen: run it on a build machine, not on your own.
param([string]$Installer, [string]$Version, [string]$Pictures)
$ErrorActionPreference = 'Stop'
$work = Join-Path $env:RUNNER_TEMP 'tokenbit-smoke'
New-Item -ItemType Directory -Force $work, $Pictures | Out-Null

function Save-Screen([string]$Name) {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $area = [System.Windows.Forms.SystemInformation]::VirtualScreen
  $picture = New-Object System.Drawing.Bitmap $area.Width, $area.Height
  $canvas = [System.Drawing.Graphics]::FromImage($picture)
  $canvas.CopyFromScreen($area.Location, [System.Drawing.Point]::Empty, $area.Size)
  $picture.Save((Join-Path $Pictures "$Name.png"))
  $canvas.Dispose(); $picture.Dispose()
}

go run ./tools/sample "$work\home"
if ($LASTEXITCODE) { throw 'no sample logs' }
Start-Process -Wait -FilePath $Installer -ArgumentList '/S'
$folder = Join-Path $env:LOCALAPPDATA 'Programs\Tokenbit'
$program = Join-Path $folder 'Tokenbit.exe'
$command = Join-Path $folder 'tokenbit.com'
foreach ($file in $program, $command, "$folder\LICENSE", "$folder\THIRD_PARTY_LICENSES") {
  if (-not (Test-Path $file)) { Get-ChildItem -Recurse $folder | Out-String | Write-Host; throw "the installer left out $file" }
}
$said = & $command version | ConvertFrom-Json
if ($said.version -ne $Version) { throw "the program says $($said.version), not $Version" }
$shell = cmd /c "cd /d `"$folder`" && tokenbit version" | ConvertFrom-Json
if ($shell.version -ne $Version) { throw 'tokenbit says nothing in cmd' }

$env:TOKENBIT_DATA_DIR = "$work\home\tokenbit"
$profileFolder = $env:USERPROFILE
$env:USERPROFILE = "$work\home"
$app = Start-Process -PassThru -FilePath $program -RedirectStandardError "$Pictures\app.log"
$env:USERPROFILE = $profileFolder
$done = $false
foreach ($second in 1..90) {
  Start-Sleep 1
  if ($app.HasExited) { throw "Tokenbit ended by itself with code $($app.ExitCode): $(Get-Content -Raw "$Pictures\app.log")" }
  $status = & $command status 2>$null | ConvertFrom-Json
  $read = @($status.sources | Where-Object { $_.files -gt 0 })
  if ($read.Count -ge 4 -and -not ($read | Where-Object { $_.pending -gt 0 -or -not $_.last_success })) { $done = $true; break }
}
if (-not $done) { & $command status; throw 'the logs were not read within 90 seconds' }
$usage = & $command usage --group-by total --from 2020-01-01 | ConvertFrom-Json
if ($usage.totals.total_tokens -lt 1000000) { throw 'no usage' }
Start-Sleep 5
Save-Screen 'window'
$app.Refresh()
"working set: {0:N0} MiB, private: {1:N0} MiB" -f ($app.WorkingSet64 / 1MB), ($app.PrivateMemorySize64 / 1MB) | Tee-Object "$Pictures\memory.txt"

if (-not $app.CloseMainWindow()) { throw 'Tokenbit has no window to close' }
if (-not $app.WaitForExit(15000)) { throw 'Tokenbit does not end with its window' }
$remove = Get-ChildItem $folder -Filter '*ninstall*.exe' | Select-Object -First 1
Start-Process -Wait -FilePath $remove.FullName -ArgumentList '/S'
Start-Sleep 5
if (Test-Path $program) { throw 'the uninstaller left the program' }
Write-Host "Tokenbit $Version works"
