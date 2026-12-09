# Mounts three small volumes whose folder listing carries no file id, FAT32, exFAT and ReFS (a Dev Drive's file
# system), each a VHD that diskpart makes, formats and mounts at a folder under the runner's temp, for canary's
# volume_windows_test.go, which CANARY_VOLUMES names them to, ; between them. The test logs each volume's kind and
# flags, object ids among them, and is red on CI where CANARY_VOLUMES names none.
$ErrorActionPreference = 'Stop'
$folders = @()
foreach ($fs in 'fat32', 'exfat', 'refs') {
  $vhd = Join-Path $env:RUNNER_TEMP "$fs.vhdx"
  $at = Join-Path $env:RUNNER_TEMP "volume-$fs"
  $script = Join-Path $env:RUNNER_TEMP "$fs.diskpart"
  New-Item -ItemType Directory -Path $at | Out-Null
  @(
    "create vdisk file=`"$vhd`" maximum=3072 type=expandable",
    "attach vdisk",
    "create partition primary",
    "format fs=$fs quick label=canary",
    "assign mount=`"$at`""
  ) | Set-Content -Path $script -Encoding ascii
  diskpart /s $script
  if ($LASTEXITCODE -ne 0) { throw "diskpart could not mount a $fs volume" }
  $folders += $at
}
"CANARY_VOLUMES=$($folders -join ';')" | Add-Content -Path $env:GITHUB_ENV
