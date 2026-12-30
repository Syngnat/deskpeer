//go:build windows

package ocr

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/terminal"
	"syngnat.top/deskpeer/internal/winlock"
)

const (
	winrtOCRTimeout    = 10 * time.Second
	createNoWindowFlag = 0x08000000
)

// winrtOCRScript invokes the built-in Windows 10/11 Windows.Media.Ocr.OcrEngine
// without external binaries or CGO. Paths and language tags are passed via
// environment variables to avoid any shell quoting/injection risk.
const winrtOCRScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Storage.StorageFile, Windows.Storage, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType=WindowsRuntime]
$null = [Windows.Globalization.Language, Windows.Globalization, ContentType=WindowsRuntime]

$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
  $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`1" + `'
})[0]
function Await-WinRT($op, $resultType) {
  $task = $asTaskGeneric.MakeGenericMethod($resultType).Invoke($null, @($op))
  $task.Wait() | Out-Null
  return $task.Result
}

$imgPath = $env:OCR_IMAGE_PATH
$langTag = $env:OCR_LANG_TAG
$engine = $null
if (-not [string]::IsNullOrWhiteSpace($langTag)) {
  try {
    $lang = [Windows.Globalization.Language]::new($langTag)
    if ([Windows.Media.Ocr.OcrEngine]::IsLanguageSupported($lang)) {
      $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($lang)
    }
  } catch {}
}
if ($null -eq $engine) {
  $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
}
if ($null -eq $engine) {
  foreach ($l in [Windows.Media.Ocr.OcrEngine]::AvailableRecognizerLanguages) {
    $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($l)
    if ($null -ne $engine) { break }
  }
}
if ($null -eq $engine) {
  Write-Output '[]'
  exit 0
}

$file = Await-WinRT ([Windows.Storage.StorageFile]::GetFileFromPathAsync($imgPath)) ([Windows.Storage.StorageFile])
$stream = Await-WinRT ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
try {
  $decoder = Await-WinRT ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
  $bitmap = Await-WinRT ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
  $res = Await-WinRT ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
  $blocks = @()
  foreach ($line in $res.Lines) {
    $minX = [double]::PositiveInfinity
    $minY = [double]::PositiveInfinity
    $maxX = 0.0
    $maxY = 0.0
    foreach ($w in $line.Words) {
      $r = $w.BoundingRect
      if ($r.X -lt $minX) { $minX = $r.X }
      if ($r.Y -lt $minY) { $minY = $r.Y }
      if (($r.X + $r.Width) -gt $maxX) { $maxX = $r.X + $r.Width }
      if (($r.Y + $r.Height) -gt $maxY) { $maxY = $r.Y + $r.Height }
    }
    if ([double]::IsInfinity($minX)) { continue }
    $blocks += [pscustomobject]@{
      text = [string]$line.Text
      x = [int][math]::Round($minX)
      y = [int][math]::Round($minY)
      width = [int][math]::Round($maxX - $minX)
      height = [int][math]::Round($maxY - $minY)
      confidence = 0.95
    }
  }
  if ($blocks.Count -eq 0) {
    Write-Output '[]'
  } else {
    $blocks | ConvertTo-Json -Compress -Depth 4
  }
} finally {
  if ($null -ne $stream) { $stream.Dispose() }
}
`

func windowsPowerShellBinary() string {
	root := strings.TrimSpace(os.Getenv("SystemRoot"))
	if root == "" {
		root = `C:\Windows`
	}
	cand := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
}

func wrapPowerShellStdinScript(script string) string {
	var b strings.Builder
	b.WriteString("& {\n")
	for _, rawLine := range strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(rawLine) == "" {
			continue
		}
		b.WriteString(rawLine)
		b.WriteByte('\n')
	}
	b.WriteString("}\n\n")
	return b.String()
}

func recognizeImageOS(parent context.Context, img image.Image, opts Options) ([]protocol.OCRTextBlock, error) {
	if winlock.IsRunningAsSystem() {
		return nil, fmt.Errorf("%w: winrt ocr requires an interactive user session rather than LocalSystem", ErrUnavailable)
	}
	tmpPath, cleanup, err := writeTempOCRImagePNG(img)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(parent, winrtOCRTimeout)
	defer cancel()

	// Windows WinRT OCR relies on .NET Framework's System.Runtime.WindowsRuntime in Windows PowerShell 5.1.
	// Wrap the readable script into a single blank-line-free & { ... } block over stdin -Command -
	// so $ErrorActionPreference = 'Stop' and exit halt atomically without base64 or dynamic ScriptBlock creation.
	psBin := windowsPowerShellBinary()
	cmd := exec.CommandContext(ctx, psBin, "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(wrapPowerShellStdinScript(winrtOCRScript))
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindowFlag,
	}
	cmd.Env = append(terminal.SanitizeChildEnv(os.Environ()),
		"OCR_IMAGE_PATH="+tmpPath,
		"OCR_LANG_TAG="+strings.TrimSpace(opts.Language),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%w: winrt ocr: %s (%v)", ErrUnavailable, msg, err)
		}
		return nil, fmt.Errorf("%w: winrt ocr: %v", ErrUnavailable, err)
	}
	return ParseWinRTOCRJSON(stdout.Bytes())
}
