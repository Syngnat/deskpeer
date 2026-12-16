package agentcli

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const codexAppxPackagePrefix = "openai.codex_"

type codexAppxPackageEntry struct {
	name string
	root string
}

func isCodexAppxPackageName(name string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), codexAppxPackagePrefix)
}

func codexAppxVersion(name string) []int {
	trimmed := strings.TrimSpace(name)
	if !isCodexAppxPackageName(trimmed) || len(trimmed) <= len(codexAppxPackagePrefix) {
		return nil
	}
	rest := trimmed[len(codexAppxPackagePrefix):]
	if i := strings.IndexByte(rest, '_'); i >= 0 {
		rest = rest[:i]
	}
	parts := strings.Split(rest, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func compareCodexAppxVersions(a, b []int) int {
	n := max(len(a), len(b))
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}

// codexAppxResourceDirs maps installed Codex MSIX packages to the resource
// directory containing the desktop client's bundled codex executable, newest
// version first.
func codexAppxResourceDirs(pkgs []codexAppxPackageEntry) []string {
	copied := append([]codexAppxPackageEntry(nil), pkgs...)
	sort.SliceStable(copied, func(i, j int) bool {
		vi, vj := codexAppxVersion(copied[i].name), codexAppxVersion(copied[j].name)
		if vi != nil && vj != nil {
			if cmp := compareCodexAppxVersions(vi, vj); cmp != 0 {
				return cmp > 0
			}
		}
		return strings.ToLower(strings.TrimSpace(copied[i].name)) > strings.ToLower(strings.TrimSpace(copied[j].name))
	})
	seen := make(map[string]struct{}, len(copied))
	out := make([]string, 0, len(copied))
	for _, pkg := range copied {
		if !isCodexAppxPackageName(pkg.name) {
			continue
		}
		root := strings.TrimSpace(pkg.root)
		if root == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(root))
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, filepath.Join(root, "app", "resources"))
	}
	return out
}
