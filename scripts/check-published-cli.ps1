# Run only on disposable GitHub-hosted machines. Use the same scripts as the public routes.
$ErrorActionPreference = 'Stop'
if ($env:HOST_KIND -ne 'github-hosted' -or $env:GITHUB_ACTIONS -ne 'true') {throw 'Disposable CI host required'}
$pin = 'internal/cliinstall/SERVED_VERSION'
$old = (git show "$($env:BASE_COMMIT):$pin").Trim()
$new = (Get-Content $pin -Raw).Trim()
if ($new -eq $old -or $new -ne (Get-Content 'internal/cliinstall/VERSION' -Raw).Trim()) {throw 'Expected a new served release'}
$ext = if ($IsWindows) {'ps1'} else {'sh'}
$bin = Join-Path $HOME $(if ($IsWindows) {'.local/bin/downbad.exe'} else {'.local/bin/downbad'})
$installer = Join-Path $env:RUNNER_TEMP "install.$ext"
if ((Test-Path $bin) -or (Test-Path "$bin.previous")) {throw 'Expected a clean installation'}
foreach ($tag in @($old,$new,$new)) {
  if ($tag -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') {throw 'Invalid release version'}
  $template = Get-Content "internal/cliinstall/install.$ext" -Raw
  [IO.File]::WriteAllText($installer,$template.Replace('@VERSION@',$tag))
  if ($IsWindows) { & pwsh -NoProfile -File $installer } else { & sh $installer }
  if ($LASTEXITCODE -ne 0) {throw "Failed installation of $tag"}
  $installed = & $bin version --json | ConvertFrom-Json
  if ($LASTEXITCODE -ne 0 -or $installed.version -cne $tag) {throw 'Unexpected installed version'}
  $hash = (Get-FileHash $bin).Hash
  if ($tag -eq $old) { $original = $hash; continue }
  if ((Get-FileHash "$bin.previous").Hash -ne $original) {throw 'Previous binary was lost'}
  if ((& $bin --help | Out-String) -notmatch 'pninefive') {throw 'Unexpected CLI help'}
  if ($current -and $current -ne $hash) {throw 'Reinstall changed the CLI'}
  $current = $hash
}
Move-Item -LiteralPath "$bin.previous" -Destination $bin -Force
if ((Get-FileHash $bin).Hash -ne $original) {throw 'Rollback hash mismatch'}
$restored = & $bin version --json | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or $restored.version -cne $old) {throw 'Rollback version mismatch'}
Write-Output "Verified clean installation, upgrade $old to $new, idempotent reinstall and rollback to $old"
