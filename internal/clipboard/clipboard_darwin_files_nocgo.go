//go:build darwin && !cgo

package clipboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

func darwinHasPNG() bool {
	info, err := runDarwinOutput("osascript", "-e", "clipboard info")
	return err == nil && clipboardInfoHasPNG(string(info))
}

func readDarwinPNG() ([]byte, error) {
	file, err := os.CreateTemp("", "deskpeer-clipboard-*.png")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	_ = file.Close()
	defer os.Remove(path)
	pathLiteral := appleScriptString(path)
	script := "set pngData to the clipboard as «class PNGf»\n" +
		"set outFile to open for access POSIX file " + pathLiteral + " with write permission\n" +
		"try\n" +
		"set eof outFile to 0\n" +
		"write pngData to outFile\n" +
		"close access outFile\n" +
		"on error errMsg\n" +
		"try\n" +
		"close access outFile\n" +
		"end try\n" +
		"error errMsg\n" +
		"end try"
	if _, err := runDarwinOutput("osascript", "-e", script); err != nil {
		return nil, err
	}
	opened, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxBytes {
		return nil, errors.New("clipboard content exceeds 8 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(opened, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, errors.New("clipboard content exceeds 8 MiB")
	}
	return data, nil
}

func writeDarwinPNG(data []byte) error {
	file, err := os.CreateTemp("", "deskpeer-clipboard-*.png")
	if err != nil {
		return err
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	script := "set the clipboard to (read (POSIX file " + appleScriptString(path) + ") as «class PNGf»)"
	_, err = runDarwinOutput("osascript", "-e", script)
	return err
}

func readDarwinFilePaths() ([]string, error) {
	script := `
ObjC.import('AppKit');
ObjC.import('Foundation');
var pb = $.NSPasteboard.generalPasteboard;
var opts = $.NSDictionary.dictionaryWithObjectForKey($(true), $.NSPasteboardURLReadingFileURLsOnlyKey);
var urls = pb.readObjectsForClassesOptions($.NSArray.arrayWithObject($.NSURL), opts);
var out = [];
if (urls) {
  for (var i = 0; i < urls.count; i++) {
    var u = urls.objectAtIndex(i);
    if (u.isFileURL) {
      var p = ObjC.unwrap(u.path);
      if (p) out.push(p);
    }
  }
}
JSON.stringify(out);
`
	raw, err := runDarwinOutput("osascript", "-l", "JavaScript", "-e", script)
	if err != nil {
		return nil, err
	}
	var paths []string
	if err := json.Unmarshal(raw, &paths); err != nil {
		return nil, err
	}
	return paths, nil
}

func writeDarwinFilePaths(paths []string) error {
	if len(paths) == 0 {
		return errors.New("clipboard file list is empty")
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	script := fmt.Sprintf(`
ObjC.import('AppKit');
ObjC.import('Foundation');
var paths = %s;
var urls = $.NSMutableArray.alloc.init;
for (var i = 0; i < paths.length; i++) {
  urls.addObject($.NSURL.fileURLWithPath($(paths[i])));
}
var pb = $.NSPasteboard.generalPasteboard;
pb.clearContents;
if (!pb.writeObjects(urls)) {
  throw new Error('writeObjects failed');
}
`, string(encoded))
	_, err = runDarwinOutput("osascript", "-l", "JavaScript", "-e", script)
	return err
}
