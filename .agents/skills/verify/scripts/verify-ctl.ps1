#!/usr/bin/env pwsh
$ErrorActionPreference = "Stop"
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$hostOS = (& go env GOHOSTOS).Trim()
if ($hostOS) {
    $env:GOOS = $hostOS
}
$target = Join-Path $scriptDir "verify_ctl.go"
if ($MyInvocation.ExpectingInput) {
    $input | & go run $target @args
} else {
    & go run $target @args
}
exit $LASTEXITCODE
