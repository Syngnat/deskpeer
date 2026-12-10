# DeskPeer 跨端 UI 公共规范与令牌真源（`ui-spec`）

本目录是 DeskPeer **电脑端（Go + MyGo）**、**Android（Kotlin + Compose）** 与 **iOS（Swift + SwiftUI）** 三端共享的唯一平台无关设计真源，设计基准为根目录 `deskpeer.pen` 中的 **N4 单色柔光陶瓷新拟态 + 145° 重点灰金属倒角 + V3 银杏叶矢量标**（电脑端 `D01`–`D11`、手机端 `M01`–`M06`）。

## 目录职责

- `styles/n4-tokens.json`：全局颜色令牌（浅色瓷雾、深色碳瓷、高对比度加深值独立定义，禁止滤镜反色）、145° 表面渐变、145°/155° 重点灰倒角描边渐变、多层内外新拟态阴影、圆角档位、间距档位、字号档位及 V3 银杏叶双瓣矢量路径。
- `motion/motion-tokens.json`：三层解耦动效令牌：
  - `shared`：三端共用基础微交互时长、缓动曲线、弹簧参数、按压缩放与无障碍 `ReduceMotion` 规则；
  - `desktop`：电脑端专属动效参数（如 `D01` 五卡片点击弹簧居中转盘三层缩放与叠放参数、分层工具栏浮窗参数、侧边抽屉参数）；
  - `mobile`：移动端专属动效参数（借鉴极简风格的右侧吸边双层悬浮球磁吸弹簧、空闲半透明衰减、虚拟鼠标点击波纹、横屏侧滑抽屉阻尼）。
- `motion/README.md`：各端公共动效库调用约定与性能红线。

## 代码生成与一致性校验

禁止手改任何 `*_gen.go`、`*Gen.kt`、`*Gen.swift` 生成文件。修改本目录 JSON 后在仓库根目录执行：

```bash
# 生成电脑端 Go 样式与动效常量（默认）
go run ./tools/gen-ui-spec

# 同时生成 Go / Android / iOS 三端令牌（移动端进入阶段 5 时开启）
go run ./tools/gen-ui-spec -target all

# 仅校验磁盘生成文件是否与 ui-spec 完全一致（CI / repoguard 自动执行）
go run ./tools/gen-ui-spec -check
```

## 新旧两套前端并存与三端物理隔离原则

1. **老前端不动、新前端独立目录**：现有 `12t` / `classic` 界面原样保留作稳定回退分支；新版 N4 界面分别放入电脑端 `cmd/deskpeer/ui_n4/`、Android `ui/n4/`、iOS `UI/N4/`，通过顶层 `ThemePreset`（`n4`）一键整套切换。
2. **业务内核只留一份**：WebRTC 会话、信令同步、Agent 托管与底层视频帧画布由新旧前端共用，禁止在 UI 目录复制业务逻辑。
3. **电脑端与移动端各自解耦**：各端只消费属于自己的生成常量与本端公共包（`styles`、`motion`、`kit`），严禁跨端杂糅或页面内硬编码色值与动画字面量。
