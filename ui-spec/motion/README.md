# DeskPeer 公共动效规范（`ui-spec/motion`）

本文件定义三端公共微交互与各端专属动效的分层规则，参数真源存放于同目录 `motion-tokens.json`，由 `tools/gen-ui-spec` 生成至对应平台包。

## 1. 三层分治原则

| 层级 | JSON 节点 | 消费方 | 典型场景 |
| :--- | :--- | :--- | :--- |
| **三端通用 (`shared`)** | `shared` | 电脑端 `internal/ui/desktop/motion`、Android `ui/n4/motion`、iOS `UI/N4/Motion` | 按钮悬停 `120ms`、按压缩放 `0.985`、菜单/浮层 `160ms/120ms`、弹窗 `180ms`、顶栏/分段滑块 `snappy` 弹簧、`ReduceMotion` 降级 |
| **电脑端专属 (`desktop`)** | `desktop` | 仅 `internal/ui/desktop/motion` | `D01` 五卡片点击弹簧居中转盘（`1.0 / 0.84 / 0.70` 三阶缩放与 `12px/18px` 边缘叠放）、会话顶部分层工具栏浮窗、`368px` 诊断抽屉 |
| **移动端专属 (`mobile`)** | `mobile` | 仅 Android `ui/n4/motion` 与 iOS `UI/N4/Motion` | `M03` 极简风格右侧吸边双层悬浮胶囊（松手边缘磁吸弹簧 + `3s` 空闲半透明至 `0.72`）、虚拟鼠标点击波纹、横屏右侧抽屉阻尼、`5s` 顶部提示自动隐去 |

## 2. 性能与无障碍铁律

1. **页面不写动画字面量**：新前端业务页面目录（`cmd/deskpeer/ui_n4/`、`android/.../ui/n4/screens/`、`ios/.../UI/N4/Screens/`）禁止直接写时长数字、弹簧阻尼或底层动画构造器，必须调用本端 `motion` 公共包导出的具名辅助函数或修饰符。
2. **仅驱动合成属性**：弹簧与过渡优先驱动位移（`Translate/Offset`）、缩放（`Scale`）与透明度（`Opacity`），禁止在动画逐帧回调内重建渐变、大列表或重排整棵会话视图树。
3. **高频指标与动画隔离**：远控会话每秒刷新的 FPS / RTT / 丢帧统计只能局部更新文本叶子节点，严禁打断进行中的转盘、抽屉或悬浮球手势动画；窗口隐藏到托盘或切入后台时暂停纯视觉轮询动画。
4. **一处接管减少动效（`ReduceMotion`）**：系统开启“减少动态效果”时，纯颜色/透明度反馈（`NonMotion: true`）保留 `90ms–120ms` 平滑过渡，所有位移、缩放与回弹直接落到目标终态。
