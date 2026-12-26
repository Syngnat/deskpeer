# DeskPeer 子系统设计参考

这些页面描述**当前行为**，不是需求历史，也不是提案。
改代码前先读对应子系统与总架构文档 [`docs/architecture.md`](../architecture.md)；改完后同一 PR 内更新文档，别让下一位 Agent 读到旧结构。

## 核心子系统

| 子系统 | 真源 | 当前文档 |
| --- | --- | --- |
| 控制面与信令服务端 | `internal/server/`、`cmd/deskpeer-server/`、`internal/store/` | [architecture.md](../architecture.md) |
| 跨端 Wire 协议与安全消息 | `internal/protocol/`、`internal/securemsg/`、`internal/auth/`、`Android ProtocolModels.kt`、`iOS ProtocolModels.swift` | [architecture.md](../architecture.md) |
| NAT 探测、打洞与 WebRTC 会话 | `internal/natprobe/`、`internal/natmap/`、`internal/session/`、`internal/netlink/` | [architecture.md](../architecture.md) |
| 被控端 Agent 与系统服务 | `internal/agentapp/`、`cmd/deskpeer-agent/`（无界面 Linux 独立薄入口）、`cmd/deskpeer-service/`、`internal/hostsession/`、`internal/consent/` | [agent.md](../agent.md) |
| 远程 AI Agent 沙箱与远程 Shell 终端 | `internal/agentcli/`、`internal/terminal/`、`internal/protocol/{agent_cli,agent_cli_upgrade,terminal}.go`、`internal/agentapp/{agent_cli_session,agent_cli_manage,agent_cli_git_worktree,agent_cli_context_meta,terminal_session}.go` | [agent-cli-and-shell.md](./agent-cli-and-shell.md) |
| DeskPeer MCP Server 与官方 Agent Skill | `internal/mcpsrv/`、`skills/deskpeer/SKILL.md`、`internal/agentapp/control_screenshot.go`、`cmd/deskpeer/{settings_mcp*,ui_n4/settings/panels_mcp_ai_agent.go}` | [mcp-and-skill.md](./mcp-and-skill.md) |
| 双向 TCP 端口转发 | `internal/portforward/`、`internal/agentapp/port_forward_session.go`、`cmd/deskpeer/port_forward_*.go`、`cmd/deskpeer/ui_n4/portforward/` | [port-forwarding.md](./port-forwarding.md) |
| 桌面端 MyGo UI 与会话控制 | `cmd/deskpeer/`、`cmd/deskpeer/uibridge/`、`cmd/deskpeer/ui_n4/`、`internal/ui/desktop/`、`internal/client/` | [platforms.md](../platforms.md)、[2026-12-03-ui-standards-and-refactor.md](../plans/2026-12-03-ui-standards-and-refactor.md) |
| 跨端 UI 令牌真源与架构门禁 | `ui-spec/`、`internal/uispec/`、`tools/gen-ui-spec/`、`internal/repoguard/ui_architecture_test.go` | [ui-spec/README.md](../../ui-spec/README.md)、[ui-spec/motion/README.md](../../ui-spec/motion/README.md) |
| 音视频采集、精简 FFmpeg 与编解码协商 | `internal/capture/`、`internal/audio/`、`internal/videostream/`、`internal/mediaexec/`、`tools/build-ffmpeg-minimal*` | [architecture.md](../architecture.md) |
| 跨平台输入注入与隐私黑屏 | `internal/input/`、`internal/privacycurtain/`、`internal/clipboard/`、`internal/filetransfer/` | [platforms.md](../platforms.md) |
| Android 控制端 | `android/app/src/main/java/top/syngnat/deskpeer/` | [android.md](../android.md) |
| iOS 控制端与 DeskPeerCore | `ios/DeskPeerCore/`、`ios/DeskPeerApp/`、`ios/project.yml` | [ios.md](./ios.md) |
| 发布、更新与仓库门禁 | `.github/workflows/`、`mygo.json`、`internal/repoguard/`、`tools/apply-branch-protection.sh` | [release.md](../release.md) |

“待补”或尚在总览页的条目不是可以跳过：第一次深入改动某个子系统时，按 [`TEMPLATE.md`](./TEMPLATE.md) 补齐独立子系统页，至少回答下面六个问题。

## 每个页面必须回答

1. **职责与边界**：这个子系统负责什么，明确不负责什么。
2. **真源**：哪个文件/类型/配置是唯一事实来源。
3. **运行时路径**：从控制端入口到被控端副作用，经过哪些层。
4. **状态与不变量**：哪些状态必须一起变，哪些值不能被默认值覆盖。
5. **失败语义**：解码失败、网络/ICE 失败、取消、超时分别意味着什么。
6. **验证**：最相关的 Go / Android / iOS / 构建命令，以及必须真机验证的平台。

## 写和改的规则

- 只写当前行为；提案写 issue/PR，不写进本目录。
- 引用函数名和文件路径，不复制大段实现。
- 不写“未来计划”“暂定”；未确认就标“未确认”。
- 行为变了就更新页面；只改文档不改代码，或只改代码不改文档，都不算完成。
- 页面控制在能读完的规模；超过 300 行就按运行时路径拆页。

模板见 [`TEMPLATE.md`](./TEMPLATE.md)。
