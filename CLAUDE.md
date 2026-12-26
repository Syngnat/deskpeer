# DeskPeer — Claude Code

仓库工作守则精简索引见根目录 [`AGENTS.md`](./AGENTS.md)，自动门禁见 [`.agents/hooks.json`](./.agents/hooks.json)，专题流程按需加载 `.agents/skills/deskpeer-*`。

改代码前必读顺序：[`LESSONS.md`](./LESSONS.md) → [`docs/code-standards.md`](./docs/code-standards.md) → [`docs/subsystems/README.md`](./docs/subsystems/README.md) 与 [`docs/architecture.md`](./docs/architecture.md)。

四条核心底线：

1. 桌面 UI 为 MyGo 原生控件（禁 WebView），改动前必读 `LESSONS.md` 全部 UI 条目并在答复末尾披露 `### UI Lessons`；遵循 [`ui-spec/README.md`](./ui-spec/README.md) 与 [`internal/repoguard/ui_architecture_test.go`](./internal/repoguard/ui_architecture_test.go)，禁手改生成物。
2. 改动 `internal/protocol/` 或 wire payload 时同步检查 Go、Android（`ProtocolModels.kt`）、iOS（`ProtocolModels.swift`），防御 `omitempty` 缺省字段与 CRLF 差异。
3. 严禁将密钥、token、TURN secret、keystore、P12 与 `.db` 放进仓库或输出；`turn`/`stun` 保持灰云 DNS-only（`signal` 仅在 `DESKPEER_TRUST_CF_PROXY=1` 时可代理）。
4. 完成改动前执行 `go test ./...`、`go vet ./...` 与 `bash tools/verify-local.sh`；未获明确指令不 commit、不 push。
