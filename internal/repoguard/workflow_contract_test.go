package repoguard

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func repoPath(parts ...string) string {
	all := append([]string{"..", ".."}, parts...)
	return filepath.Join(all...)
}

func readRepoFile(t *testing.T, parts ...string) string {
	t.Helper()
	path := repoPath(parts...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func TestWorkflowGateContracts(t *testing.T) {
	cases := []struct {
		path  []string
		wants []string
	}{
		{
			path: []string{".github", "workflows", "ci.yml"},
			wants: []string{
				"name: CI Gate",
				`.plan.result == "success"`,
				"repoguard",
				"test",
				"cross-build",
				"android",
				"ios",
				"skip_all",
			},
		},
		{
			path: []string{".github", "workflows", "release.yml"},
			wants: []string{
				"name: Verify CI Gate",
				"allow_missing_ci",
				`select(.name == "CI Gate")`,
				"completed_at",
				"actions/runs/",
				"needs: verify_ci",
				"*.tar.gz|update-*.json|install.ps1|install.sh)",
				"deploy-server:",
				"needs: [verify, publish]",
				"scp -C",
				"deploy/server/upgrade-server.sh",
				"tools/sign-agent-update",
				"-mirror-only",
				"deskpeer-agent-lite-${VERSION}-linux-amd64.tar.gz",
				"deskpeer-agent-lite-${VERSION}-linux-arm64.tar.gz",
				"update-agent-linux-amd64.json",
				"update-agent-linux-arm64.json",
			},
		},
		{
			path:  []string{"tools", "apply-branch-protection.sh"},
			wants: []string{"CI Gate"},
		},
	}

	for _, tc := range cases {
		content := readRepoFile(t, tc.path...)
		for _, want := range tc.wants {
			if !strings.Contains(content, want) {
				t.Fatalf("%s must contain %q; CI/release gate contract would break", filepath.Join(tc.path...), want)
			}
		}
	}

	releaseYML := readRepoFile(t, ".github", "workflows", "release.yml")
	if strings.Contains(releaseYML, "migration manifest") {
		t.Fatal(".github/workflows/release.yml must no longer upload migration update-*.json manifests to the main release")
	}
	if strings.Contains(releaseYML, "brew install pkg-config nasm cmake meson ninja") {
		t.Fatal(".github/workflows/release.yml must not install meson or upgrade preinstalled tools via bare brew install on macos-15-intel (see L-092)")
	}
	for _, want := range []string{
		"HOMEBREW_NO_AUTO_UPDATE",
		"HOMEBREW_NO_INSTALL_UPGRADE",
		"HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK",
		"meson-venv",
	} {
		if !strings.Contains(releaseYML, want) {
			t.Fatalf(".github/workflows/release.yml missing %q guard for macos-media dependency install (see L-092)", want)
		}
	}
	if strings.Contains(releaseYML, "brew install xcodegen") {
		t.Fatal(".github/workflows/release.yml must not run bare `brew install xcodegen` on macos-15-intel (see L-092 / L-098)")
	}
	ciYML := readRepoFile(t, ".github", "workflows", "ci.yml")
	if strings.Contains(ciYML, "brew install xcodegen") {
		t.Fatal(".github/workflows/ci.yml must not run bare `brew install xcodegen` on macos-15-intel (see L-092 / L-098)")
	}
}

func TestMinimalFFmpegSVTAV1SmokeContracts(t *testing.T) {
	files := [][]string{
		{"tools", "build-ffmpeg-minimal.ps1"},
		{"tools", "build-ffmpeg-minimal-linux.sh"},
		{"tools", "build-ffmpeg-minimal-macos.sh"},
		{".github", "workflows", "release.yml"},
	}
	const wantSmokeSnippet = "-fps_mode passthrough -c:v libsvtav1 -pix_fmt yuv420p -preset 9 -svtav1-params rc=2:pred-struct=1:fast-decode=1:tile-columns=1:tile-rows=1:lookahead=0:fps-num=30:fps-denom=1"
	for _, parts := range files {
		content := readRepoFile(t, parts...)
		rel := filepath.Join(parts...)
		if !strings.Contains(content, wantSmokeSnippet) {
			t.Fatalf("%s missing required SVT-AV1 smoke-test flags %q", rel, wantSmokeSnippet)
		}
		if strings.Contains(content, "-fps_mode cfr") {
			t.Fatalf("%s must not use -fps_mode cfr in minimal FFmpeg smoke checks (see L-018)", rel)
		}
	}

	ps1Raw, err := os.ReadFile(repoPath("tools", "build-ffmpeg-minimal.ps1"))
	if err != nil {
		t.Fatalf("read build-ffmpeg-minimal.ps1: %v", err)
	}
	if !strings.Contains(string(ps1Raw), "\r\n") {
		t.Fatal("tools/build-ffmpeg-minimal.ps1 must retain CRLF line endings")
	}
}

func TestReleaseVersionSyncContract(t *testing.T) {
	var mygoCfg struct {
		Version string `json:"version"`
		Updates struct {
			PublicKey string `json:"publicKey"`
		} `json:"updates"`
	}
	mygoRaw := readRepoFile(t, "mygo.json")
	if err := json.Unmarshal([]byte(mygoRaw), &mygoCfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if mygoCfg.Updates.PublicKey != "" {
		selfUpdateGo := readRepoFile(t, "internal", "updatecache", "selfupdate.go")
		wantKey := `const OfficialUpdatePublicKey = "` + mygoCfg.Updates.PublicKey + `"`
		if !strings.Contains(selfUpdateGo, wantKey) {
			t.Fatalf("internal/updatecache/selfupdate.go missing %q", wantKey)
		}
	}
	semverRe := regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	if !semverRe.MatchString(mygoCfg.Version) {
		t.Fatalf("mygo.json version %q does not match semver X.Y.Z", mygoCfg.Version)
	}

	gradle := readRepoFile(t, "android", "app", "build.gradle.kts")
	verNameMatch := regexp.MustCompile(`versionName\s*=\s*"([^"]+)"`).FindStringSubmatch(gradle)
	if len(verNameMatch) < 2 {
		t.Fatal("android/app/build.gradle.kts missing versionName")
	}
	if verNameMatch[1] != mygoCfg.Version {
		t.Fatalf("android versionName=%q, want %q", verNameMatch[1], mygoCfg.Version)
	}

	verCodeMatch := regexp.MustCompile(`versionCode\s*=\s*([0-9]+)`).FindStringSubmatch(gradle)
	if len(verCodeMatch) < 2 {
		t.Fatal("android/app/build.gradle.kts missing versionCode")
	}
	verCode, err := strconv.Atoi(verCodeMatch[1])
	if err != nil || verCode <= 0 {
		t.Fatalf("android versionCode=%q must be a positive integer", verCodeMatch[1])
	}

	serverGo := readRepoFile(t, "internal", "server", "server.go")
	wantServerVer := `const Version = "` + mygoCfg.Version + `"`
	if !strings.Contains(serverGo, wantServerVer) {
		t.Fatalf("internal/server/server.go missing %q", wantServerVer)
	}

	buildinfoGo := readRepoFile(t, "internal", "buildinfo", "version.go")
	if !strings.Contains(buildinfoGo, wantServerVer) {
		t.Fatalf("internal/buildinfo/version.go missing %q", wantServerVer)
	}

	iosProj := readRepoFile(t, "ios", "project.yml")
	wantMarketing := `MARKETING_VERSION: "` + mygoCfg.Version + `"`
	wantBuild := `CURRENT_PROJECT_VERSION: "` + verCodeMatch[1] + `"`
	if !strings.Contains(iosProj, wantMarketing) || !strings.Contains(iosProj, wantBuild) {
		t.Fatalf("ios/project.yml must contain %q and %q", wantMarketing, wantBuild)
	}

	changelog := readRepoFile(t, "CHANGELOG.md")
	wantHeading := "## " + mygoCfg.Version
	foundHeading := false
	for _, line := range strings.Split(changelog, "\n") {
		if line == wantHeading {
			foundHeading = true
			break
		}
	}
	if !foundHeading {
		t.Fatalf("CHANGELOG.md missing exact section heading %q", wantHeading)
	}
}

func TestAgentWorkflowDocsExist(t *testing.T) {
	requiredFiles := [][]string{
		{"AGENTS.md"},
		{"CLAUDE.md"},
		{"LESSONS.md"},
		{"docs", "code-standards.md"},
		{"docs", "agents", "loops.md"},
		{"docs", "subsystems", "README.md"},
		{"docs", "subsystems", "TEMPLATE.md"},
		{"docs", "branch-protection.md"},
		{".github", "pull_request_template.md"},
		{".github", "CODEOWNERS"},
		{"tools", "verify-local.sh"},
		{".githooks", "pre-push"},
		{"ui-spec", "README.md"},
		{"ui-spec", "motion", "README.md"},
	}

	for _, parts := range requiredFiles {
		content := readRepoFile(t, parts...)
		if strings.TrimSpace(content) == "" {
			t.Fatalf("%s must not be empty", filepath.Join(parts...))
		}
	}

	lessons := readRepoFile(t, "LESSONS.md")
	if !strings.HasPrefix(lessons, "<!-- reviewed-through:") {
		t.Fatal("LESSONS.md must start with <!-- reviewed-through: marker")
	}
	if !strings.Contains(lessons, "ui_architecture_test.go") {
		t.Fatal("LESSONS.md must reference ui_architecture_test.go")
	}

	standards := readRepoFile(t, "docs", "code-standards.md")
	for _, ref := range []string{"ui-spec/README.md", "ui_architecture_test.go"} {
		if !strings.Contains(standards, ref) {
			t.Fatalf("docs/code-standards.md must reference %s", ref)
		}
	}

	agents := readRepoFile(t, "AGENTS.md")
	for _, ref := range []string{"LESSONS.md", "docs/code-standards.md", "tools/verify-local.sh", "ui-spec/README.md", "ui_architecture_test.go"} {
		if !strings.Contains(agents, ref) {
			t.Fatalf("AGENTS.md must reference %s", ref)
		}
	}
}

func TestWindowsVirtualDisplayDriverContracts(t *testing.T) {
	license := readRepoFile(t, "drivers", "windows", "deskpeer-idd", "LICENSE")
	if !strings.Contains(license, "Microsoft Public License (MS-PL)") {
		t.Fatal("drivers/windows/deskpeer-idd/LICENSE must contain the full MS-PL license text")
	}

	notice := readRepoFile(t, "drivers", "windows", "deskpeer-idd", "NOTICE.md")
	for _, want := range []string{"Microsoft", "RustDeskIddDriver", "MS-PL"} {
		if !strings.Contains(notice, want) {
			t.Fatalf("drivers/windows/deskpeer-idd/NOTICE.md missing attribution %q", want)
		}
	}

	inf := readRepoFile(t, "drivers", "windows", "deskpeer-idd", "DeskPeerIddDriver.inf")
	for _, want := range []string{
		"UmdfExtensions = IddCx0102",
		"DeskPeerIddDriver",
		`D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;UD)`,
	} {
		if !strings.Contains(inf, want) {
			t.Fatalf("DeskPeerIddDriver.inf missing required contract %q", want)
		}
	}
	for _, forbidden := range []string{";;;WD)", ";;;BU)", ";;;AU)", ";;;IU)"} {
		if strings.Contains(inf, forbidden) {
			t.Fatalf("DeskPeerIddDriver.inf must not grant GA IOCTL permissions to unprivileged principal %q", forbidden)
		}
	}

	vcxproj := readRepoFile(t, "drivers", "windows", "deskpeer-idd", "DeskPeerIddDriver.vcxproj")
	for _, want := range []string{
		"<IDDCX_VERSION_MAJOR>1</IDDCX_VERSION_MAJOR>",
		"<IDDCX_VERSION_MINOR>2</IDDCX_VERSION_MINOR>",
		"/DIDDCX_MINIMUM_VERSION_REQUIRED=2",
	} {
		if !strings.Contains(vcxproj, want) {
			t.Fatalf("DeskPeerIddDriver.vcxproj missing Win10 1809/LTSC 2019 IddCx 1.2 contract %q", want)
		}
	}
	if strings.Contains(vcxproj, "/DIDDCX_VERSION_MAJOR=") || strings.Contains(vcxproj, "/DIDDCX_VERSION_MINOR=") {
		t.Fatal("DeskPeerIddDriver.vcxproj must not duplicate /DIDDCX_VERSION_* in AdditionalOptions (causes C4005 under WDK /WX)")
	}

	for _, wf := range [][]string{{".github", "workflows", "ci.yml"}, {".github", "workflows", "release.yml"}} {
		content := readRepoFile(t, wf...)
		if !strings.Contains(content, "windows-vdd:") {
			t.Fatalf("%s must define windows-vdd job", filepath.Join(wf...))
		}
	}
}

func TestMacOSFFmpegCrossSymbolCheckAvoidsPipefailSIGPIPE(t *testing.T) {
	script := readRepoFile(t, "tools", "build-ffmpeg-minimal-macos.sh")
	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "printf '%s\\n'") && strings.Contains(trimmed, "| grep -Fq") {
			t.Fatalf("tools/build-ffmpeg-minimal-macos.sh must not pipe printf into grep -Fq under pipefail: printf gets SIGPIPE after grep -q finds an early match, and pipefail turns that into a false \"missing symbol\" failure: %s", trimmed)
		}
	}
	if !strings.Contains(script, `grep -Fq "$sym" <<<"$nm_syms"`) {
		t.Fatal("cross-compiled FFmpeg symbol check must read nm output through a here-string")
	}
}

func TestReleaseWorkflowMobileManifestUsesCanonicalTagURLs(t *testing.T) {
	wf := readRepoFile(t, ".github", "workflows", "release.yml")
	marker := `"release-assets/mobile-release.json"`
	idx := strings.Index(wf, marker)
	if idx < 0 {
		t.Fatalf("release.yml missing %s generator block", marker)
	}
	end := strings.Index(wf[idx:], `gh release upload "$tag" release-assets/mobile-release.json`)
	if end < 0 {
		t.Fatal("release.yml missing mobile-release.json upload after generator block")
	}
	block := wf[idx : idx+end]

	for _, want := range []string{
		`f"https://github.com/{repo}/releases/download/{tag}/{name}"`,
		`f"https://github.com/{repo}/releases/tag/{tag}"`,
		`"tag_name": tag`,
		`urls = [manifest["html_url"], *(a["browser_download_url"] for a in assets)]`,
		`if any("untagged-" in u for u in urls):`,
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("release.yml mobile-release.json generator missing canonical URL contract %q", want)
		}
	}
	for _, forbidden := range []string{
		`item.get("url")`,
		`rel.get("url")`,
		`if "untagged-" in rendered:`,
	} {
		if strings.Contains(block, forbidden) {
			t.Fatalf("release.yml mobile-release.json must not contain %q (draft URL copy or prose-scanning false positive)", forbidden)
		}
	}
}

func TestWorkflowMobilePipelineAndConfigContracts(t *testing.T) {
	releaseYML := readRepoFile(t, ".github", "workflows", "release.yml")
	ciYML := readRepoFile(t, ".github", "workflows", "ci.yml")

	if strings.Contains(releaseYML, "vars.DESKPEER_MIRROR_BASE") {
		t.Fatal("release.yml must source DESKPEER_MIRROR_BASE from secrets rather than workflow-level vars")
	}
	if !strings.Contains(releaseYML, "secrets.DESKPEER_MIRROR_BASE") {
		t.Fatal("release.yml must pass secrets.DESKPEER_MIRROR_BASE to build steps")
	}

	for _, want := range []string{
		"  android:\n    needs: [verify]",
		"  ios:\n    needs: [verify]\n    runs-on: macos-15-intel",
		"gradle/actions/setup-gradle@v4",
		"ios/.build/source-packages",
	} {
		if !strings.Contains(releaseYML, want) {
			t.Fatalf("release.yml missing mobile pipeline optimization %q", want)
		}
	}

	for _, want := range []string{
		"gradle/actions/setup-gradle@v4",
		"  ios:\n    needs: plan\n    if: needs.plan.outputs.ios == 'true'\n    runs-on: macos-15-intel",
		"ios/.build/source-packages",
	} {
		if !strings.Contains(ciYML, want) {
			t.Fatalf("ci.yml missing mobile pipeline optimization %q", want)
		}
	}
}

func TestUpdateCacheDoesNotImportMyGoOrPurego(t *testing.T) {
	dir := repoPath("internal", "updatecache")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, imp := range file.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if importPath == "github.com/egoist/mygo" ||
				strings.HasPrefix(importPath, "github.com/egoist/mygo/") ||
				importPath == "github.com/ebitengine/purego" ||
				strings.HasPrefix(importPath, "github.com/ebitengine/purego/") {
				t.Fatalf("internal/updatecache/%s must not import %q (pulls purego cgo_import_dynamic into static Linux/OpenWrt deskpeer-agent; inject desktop proxy callback from cmd/deskpeer instead)", entry.Name(), importPath)
			}
		}
	}
}

func withEnvOverrides(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		skip := false
		for ovK := range overrides {
			if strings.EqualFold(k, ovK) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, kv)
		}
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func TestStandaloneLinuxAgentDepsExcludeMyGoAndPurego(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run("linux-"+arch, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-f", `{{range .Deps}}{{.}}{{"\n"}}{{end}}`, "./cmd/deskpeer-agent")
			cmd.Dir = repoPath()
			cmd.Env = withEnvOverrides(os.Environ(), map[string]string{
				"CGO_ENABLED": "0",
				"GOOS":        "linux",
				"GOARCH":      arch,
			})
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list linux/%s ./cmd/deskpeer-agent failed: %v\n%s", arch, err, string(out))
			}
			for _, dep := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
				dep = strings.TrimSpace(dep)
				if dep == "" {
					continue
				}
				if dep == "github.com/egoist/mygo" ||
					strings.HasPrefix(dep, "github.com/egoist/mygo/") ||
					dep == "github.com/ebitengine/purego" ||
					strings.HasPrefix(dep, "github.com/ebitengine/purego/") {
					t.Fatalf("linux/%s ./cmd/deskpeer-agent transitively depends on forbidden package %q (turns CGO_ENABLED=0 binary into dynamic glibc ELF that fails on OpenWrt/musl)", arch, dep)
				}
			}
		})
	}
}

func TestStaticLinuxAgentWorkflowContracts(t *testing.T) {
	for _, parts := range [][]string{
		{".github", "workflows", "release.yml"},
		{".github", "workflows", "ci.yml"},
	} {
		content := readRepoFile(t, parts...)
		rel := filepath.Join(parts...)
		for _, want := range []string{
			"github.com/ebitengine/purego",
			"readelf -lW",
			"INTERP|DYNAMIC",
			`<<< "$modinfo"`,
			`<<< "$phdrs"`,
		} {
			if !strings.Contains(content, want) {
				t.Fatalf("%s must contain %q to guard against dynamically linked Linux deskpeer-agent binaries", rel, want)
			}
		}
	}
	ciYML := readRepoFile(t, ".github", "workflows", "ci.yml")
	if !strings.Contains(ciYML, "./cmd/deskpeer-buildprep ./tools/...") {
		t.Fatal(".github/workflows/ci.yml must test and vet ./tools/... (including tools/sign-agent-update)")
	}
}
