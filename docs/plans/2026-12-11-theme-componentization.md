# DeskPeer 三主题统一组件化设计方案（Phase 0）

- **日期**：2026-12-11
- **代码基线**：`6dcb3c3`（`upstream/main`）
- **适用范围**：桌面端（Go + MyGo）、Android（Kotlin + Jetpack Compose）、iOS（Swift + SwiftUI）
- **状态**：设计稿，未开始实现；本文只定义目标、契约、迁移顺序与验收标准。

---

## 1. 背景与目标

### 1.1 要解决的问题

当前三套主题（`12t`、`n4`、`minimal`）基本是**三套页面树**，基础控件也各写一份：

- 主按钮、卡片、输入框、分段控件、开关行、状态胶囊、菜单行、底栏在每端都有 2～3 份实现；
- 连接弹窗、登录校验、终端头/软键条、文件管理顶栏、设置里的更新/ICE/TURN/解码器区块，在 N4 与 12T/极简之间重复；
- 12T 与极简共用一套扁平 `palette`，N4 另有一套包含渐变、倒角、阴影的材质体系；
- 每次改 UI 需要人工记得「三端 × 三主题」，容易漏。

### 1.2 目标

1. **一套组件契约**：同一端内，三套主题使用同一组组件 API、同一套状态与交互语义。
2. **主题只提供样式**：主题差异通过 token + material renderer 表达，不在页面或组件里写 `if preset`。
3. **页面壳保留变体**：Home/Settings/Session 等信息架构差异大的页面，保留 N4/12T/极简布局变体，不强并成一棵树。
4. **新增 UI 有固定落点**：以后新增按钮/卡片/设置项时，优先复用共享组件；确需新组件时，三套主题的 token 必须同时补齐。
5. **不改变现有行为**：主题 ID、服务端同步、深浅色逻辑、用户可见文案与现有视觉在迁移阶段保持不变，除非该 PR 明确声明是视觉调整。

### 1.3 非目标

- 不合并 Home/Session/Terminal/FileManager 的整页布局；
- 不引入 WebView、跨端 UI 框架或 CSS；
- 不修改主题 ID、wire protocol、服务端 `available_presets` 契约；
- 不重构会话/媒体内核（WebRTC、Metal、VideoToolbox、编解码）；
- 不在本阶段做大规模视觉改版；组件化优先保证「换实现不换外观」。

---

## 2. 现状结论

| 维度 | 桌面 | Android | iOS |
|---|---|---|---|
| 主题路由 | `isN4Active()` 整树分支；极简独立页面 + 复用 12T 设置/会话 | `AppRoot` 的 `useMinimal`/`useN4` 分支 | `DeskPeerApp` 的 `useMinimal`/`useN4` 分支 |
| 12T/极简关系 | 极简复用 12T 设置、会话、弹窗 | 极简复用 12T 设置、会话 | 极简仅 4 个独立页面，会话/终端/文件/设置回落 12T |
| N4 | 独立 `ui_n4/`，约 1 万行 | 独立 `ui/n4/`，54 文件约 1.42 万行 | 独立 `UI/N4/`，41 文件约 0.98 万行 |
| 调色板 | 12T/极简共用 `palette`；N4 用 `styles.Tokens` | `DeskPeerPalette` vs `N4Palette` | `DeskPeerPalette` vs `N4Palette` |
| 基础组件 | `components.go` / `minimal_components.go` / `kit` | `DeskPeerUi.kt` / `MinimalComponents.kt` / N4 kit | `DeskPeerComponents.swift` / `MinimalComponents.swift` / N4 kit |

关键判断：

- **极简不是第三套完整 UI**，而是「12T 骨架 + 极简色板 + 少量独立页面」。因此 12T/极简可以先统一，成本最低。
- **N4 是真正的分叉**：独立页面树 + 陶瓷材质。统一组件时，N4 应作为 `ceramic` material 的一种实现，而不是单独一套组件。
- 已有跨主题复用先例：Android `QrScannerDialog`、`InlineKeyboardBar`、`N4AgentSessionScreen`；iOS `QrScannerSheet`、`UpdatePromptSheet`、`N4Motion`、虚拟鼠标/IME 底层控件；桌面 `icons` 注册表与 `n4HostOverlayPalette` 反向映射。说明「一套组件 + 多主题样式」模型成立。

---

## 3. 设计原则

1. **组件行为固定，主题只换样式**
   组件负责结构、交互、状态、可访问性；主题负责颜色、排版、间距、圆角、边框、材质、动效参数。

2. **主题 = token + material family**
   - `12t`、`minimal`：`flat` material；
   - `n4`：`ceramic` material；
   - 未来新增主题优先新增 token 集，而不是新增组件实现。

3. **页面壳保留变体**
   页面可以按主题选择不同布局壳，但页面内部的叶子组件、表单区块、状态展示必须来自共享组件层。

4. **组件零业务、零文案、零全局状态**
   共享组件只接收 props + 回调 + 已本地化字符串；不 import `*app`、`client.Device`、`uibridge`，不调用 `tr()`/`L10n.t`，不读取全局主题 store。

5. **先兼容后迁移**
   现有 N4 kit / 12T 组件 / 极简组件先保留为薄包装，内部调用共享组件；确认视觉一致后再逐步迁移页面调用点。

6. **门禁先行**
   新增共享目录必须纳入行数与裸样式检查；`ui-spec` 必须做多 preset 校验；共享组件中禁止出现 `themePreset`/`isN4`/`isMinimal` 分支。

以上规则与 `LESSONS.md` 的 L-027（三端 × 三主题）、L-028（布局稳定）、L-029（视觉质感）以及 L-090/091/093/095/105（会话组件）保持一致。

---

## 4. 目标架构

### 4.1 分层

```text
页面壳（N4 / 12T / minimal，保留布局变体）
        ↓
共享组件层（Button / Card / Field / Segmented / ListRow / ...）
        ↓
ThemeStyle（语义 token + material 描述）
        ↓
Material Renderer（flat / ceramic）
        ↓
平台原生绘制（MyGo / Compose / SwiftUI）
```

### 4.2 主题模型

```text
ThemeStyle =
    id / dark
  + colors（语义颜色）
  + typography（语义字号/字重/行高）
  + spacing / radii
  + surfaces（每个语义表面的完整样式）
  + components（组件 recipe，引用上述 token）
  + material（flat | ceramic）
  + motionProfile（standard | tactile）
```

- `flat`：纯色填充、1px 边框、轻阴影或无阴影；
- `ceramic`：渐变填充、倒角、多层内外阴影、specular；
- 两者共用同一 `SurfaceStyle` 数据结构和同一个 `Surface` renderer 入口，差异只体现在数据与 renderer 分支。

### 4.3 组件契约

组件契约平台无关，三端使用同名、同语义的组件：

| 组件 | 变体 | 关键 props | 状态 |
|---|---|---|---|
| `Button` | primary / secondary / ghost / danger；sm / md | label、icon、trailingIcon、loading、disabled、fullWidth、onClick | default / hover / pressed / focus / disabled / loading |
| `IconButton` | ghost / solid | icon、tooltip、disabled、onClick | 同上 |
| `Card` | base / hero / inset / interactive | padding、gap、content | default / hover / selected / disabled |
| `Field` | text / secure / search / textarea | label、value、placeholder、error、helper、leading/trailing、focused | default / focus / error / disabled |
| `Segmented` | thumb / chips / groove | items、selectedIndex、disabledIndices、onSelect | default / selected / disabled |
| `ToggleRow` | switch / checkbox | title、description、checked、disabled、onChange | default / disabled |
| `Slider` | single / range | value、range、midValue、disabled、onChange | default / focus / disabled |
| `StatusPill` | neutral / success / warning / danger / accent | label、dot | default |
| `ListRow` | default / device / file | leading、title、subtitle、status、trailing、selected、onClick | default / hover / selected / disabled |
| `MenuRow` | default | icon、label、shortcut、danger、disabled、onClick | default / hover / disabled |
| `SectionHeader` | default | title、subtitle、action | default |
| `BottomBar` | tabs / pills | items、selected、onSelect | default |
| `TopBar` | default | title、back、actions、safeArea | default |
| `Modal` | dialog / sheet / drawer | title、body、actions、size、onDismiss | open / close |
| `Toast` | info / success / warning / danger | message、action、duration | visible |
| `EmptyState` | default | icon、title、description、action | default |
| `Avatar` | image / initials | source、size | default |

第一轮（PR 2）先做 6 个核心组件：`Button`、`Card`、`Field`、`Segmented`、`StatusPill`、`MenuRow`；第二批（PR 4）再做 `ToggleRow`、`ListRow`、`BottomBar`、`Modal`、`Toast`。

### 4.4 跨端职责

- **不能共享代码**：Go/Kotlin/Swift 各自原生实现，禁止 WebView 或跨端 UI 框架。
- **可以共享**：
  - `ui-spec` 多主题 token JSON；
  - 组件契约/清单（同名、同语义、同状态）；
  - 验收矩阵与关键测试用例；
  - 本地化 key 与图标语义名。

---

## 5. Token 设计

### 5.1 三层 token

1. **Primitive**：原始色值、字号、间距、圆角、阴影、渐变、倒角。
2. **Semantic**：`canvasBg`、`surface`、`textPrimary`、`accent`、`danger`、`stageBg` 等语义角色。
3. **Component**：`button.primary`、`card.hero`、`field.default`、`segmented.groove` 等 recipe，引用 primitive/semantic token。

目标：页面和组件只读 semantic/component token，不出现裸色值。

### 5.2 `ui-spec` schema v2（示意）

```json
{
  "schemaVersion": 2,
  "presetId": "minimal",
  "nameZh": "极简",
  "nameEn": "Minimal",
  "material": "flat",
  "colors": {
    "canvasBg": { "light": "#F4F7FB", "dark": "#0B1220" },
    "surface": { "light": "#FFFFFF", "dark": "#151D28" },
    "textPrimary": { "light": "#18212B", "dark": "#F2F5F9" },
    "accent": { "light": "#2961EC", "dark": "#6E9BFF" },
    "accentText": { "light": "#FFFFFF", "dark": "#0B1220" }
  },
  "typography": {
    "sansFamily": "system",
    "monoFamily": "monospace",
    "styles": {
      "title": { "size": 20, "weight": 600, "lineHeight": 28 },
      "body": { "size": 14, "weight": 400, "lineHeight": 20 },
      "label": { "size": 12, "weight": 500, "lineHeight": 16 },
      "caption": { "size": 12, "weight": 400, "lineHeight": 16 },
      "mono": { "size": 12, "weight": 400, "lineHeight": 16 }
    }
  },
  "spacing": { "xs": 4, "sm": 8, "md": 12, "lg": 16, "xl": 24, "xxl": 32 },
  "radii": { "sm": 8, "md": 12, "lg": 16, "xl": 20, "pill": 999 },
  "surfaces": {
    "card": {
      "kind": "flat",
      "light": { "fill": "#FFFFFF", "border": "#E6EBF2", "content": "#18212B" },
      "dark": { "fill": "#1B2430", "border": "#2B3645", "content": "#F2F5F9" },
      "borderWidth": 1,
      "radius": "lg",
      "shadows": []
    },
    "buttonPrimary": {
      "kind": "flat",
      "light": { "fill": "#2961EC", "border": "#2961EC", "content": "#FFFFFF" },
      "dark": { "fill": "#6E9BFF", "border": "#6E9BFF", "content": "#0B1220" },
      "borderWidth": 0,
      "radius": "pill",
      "shadows": []
    },
    "buttonSecondary": {
      "kind": "flat",
      "light": { "fill": "#FFFFFF", "border": "#D8DFEA", "content": "#18212B" },
      "dark": { "fill": "#1B2430", "border": "#2B3645", "content": "#F2F5F9" },
      "borderWidth": 1,
      "radius": "pill",
      "shadows": []
    },
    "cardHero": {
      "kind": "flat",
      "light": { "fill": "#FFFFFF", "border": "#E6EBF2", "content": "#18212B" },
      "dark": { "fill": "#1B2430", "border": "#2B3645", "content": "#F2F5F9" },
      "borderWidth": 1,
      "radius": "xl",
      "shadows": []
    }
  },
  "components": {
    "button": {
      "primary": {
        "surface": "buttonPrimary",
        "height": 40,
        "paddingX": 18,
        "gap": 8,
        "font": "label",
        "fontWeight": 600,
        "iconSize": 16
      },
      "secondary": {
        "surface": "buttonSecondary",
        "height": 40,
        "paddingX": 16,
        "gap": 8,
        "font": "label",
        "fontWeight": 500,
        "iconSize": 16
      }
    },
    "card": {
      "base": { "surface": "card", "padding": "lg", "gap": "sm" },
      "hero": { "surface": "cardHero", "padding": "xl", "gap": "md" }
    }
  }
}
```

N4 的 preset 使用 `"material": "ceramic"`，`surfaces` 保留现有 `gradient`、`chamfer`、`shadows` 描述；12T/极简使用 `"material": "flat"` 与纯色/细边框描述。

### 5.3 必需 token

**颜色角色**（三端一致）：

`canvasBg`、`surface`、`surfaceAlt`、`surfaceHover`、`border`、`controlBorder`、`textPrimary`、`textSecondary`、`textMuted`、`textOnPrimary`、`accent`、`accentSoft`、`accentBorder`、`accentText`、`success`、`successSoft`、`warning`、`warningSoft`、`danger`、`dangerSoft`、`focusRingSolid`、`divider`、`stageBg`、`stageSurface`、`stageRaised`、`stageBorder`、`stageText`、`stageMuted`、`stageAccent`、`stageAccentText`、`stageDanger`、`videoCanvasBg`。

**排版角色**：`display`、`title`、`heading`、`body`、`label`、`caption`、`mono`。

**间距**：`xs`、`sm`、`md`、`lg`、`xl`、`xxl`。

**圆角**：`sm`、`md`、`lg`、`xl`、`pill`。

**材质**：`flat`、`ceramic`。

### 5.4 生成器与兼容

- `internal/uispec` 从「固定读取 `n4-tokens.json`」改为「读取 manifest 中的全部 preset」；
- 每个 preset 生成到各端独立的 `tokens_gen` 命名空间：
  - 桌面：`styles/n4_gen.go`、`styles/12t_gen.go`、`styles/minimal_gen.go`（文件名以实现为准）；
  - Android：`ui/design/tokens/N4TokensGen.kt` 等；
  - iOS：`UI/Design/Tokens/N4TokensGen.swift` 等。
- **兼容策略**：第一阶段保留现有 N4 生成文件与 import 路径，新增文件并存；共享层通过适配器读取。等页面迁移完成后再删除旧路径，避免一次性大迁移。
- `tools/gen-ui-spec -check` 必须覆盖所有 preset 和所有输出路径。

### 5.5 Token 校验（新增门禁）

1. **完整性**：每个 preset 必须包含全部必需颜色/排版/间距/圆角/材质 key。
2. **引用有效性**：`components` 中引用的 `surface`、`font`、`radius`、`color` 必须存在。
3. **Preset 对齐**：三套 preset 的 `components` 必须拥有相同的组件 key 与 variant key。新增一个 `button.loading` 或 `card.interactive` 时，三套 preset 必须同时补齐，否则测试失败。
4. **生成同步**：所有生成文件与 JSON 字节级一致。

第 3 条是防止「以后改 UI 漏主题」的核心门禁。

---

## 6. 组件设计

### 6.1 组件 API 约定

- 三端同名：`Button`、`Card`、`Field`、`Segmented`、`ToggleRow`、`StatusPill`、`ListRow`、`MenuRow`、`BottomBar`、`Modal`、`Toast`。
- props 语义一致：`variant`、`size`、`disabled`、`loading`、`selected`、`icon`、`onClick`。
- 组件不决定文案：`label`/`title`/`message` 一律由调用方传入已本地化字符串。
- 组件不决定主题：通过 `ThemeStyle` 环境/参数读取样式；不出现 `themePreset == ...`。
- 组件不持有业务状态：选中、展开、输入值等由页面/状态层传入。

### 6.2 关键组件契约

**Button**

```text
Button(
  label: string,
  variant: primary | secondary | ghost | danger,
  size: sm | md,
  icon?: IconName,
  trailingIcon?: IconName,
  loading?: bool,
  disabled?: bool,
  fullWidth?: bool,
  onClick: () => void
)
```

- 高度、左右 padding、圆角、字号、字重、图标尺寸全部来自 `components.button.<variant>`；
- `loading` 时保留原宽度，内容换成 spinner，禁止宽度跳动（L-028）；
- `disabled` 时降低透明度并禁用点击，保留原位置（L-095）；
- hover/pressed 只改颜色/阴影，不做缩放（L-029）。

**Card**

```text
Card(
  variant: base | hero | inset | interactive,
  padding?: SpaceRole,
  gap?: SpaceRole,
  selected?: bool,
  onClick?: () => void,
  content: () => void
)
```

- `interactive` 才有 hover/pressed；普通卡片不响应悬停；
- 材质由 `surface` 决定，flat 用纯色+边框，ceramic 用渐变+倒角+阴影；
- 圆角、阴影、内边距来自 token。

**Field**

```text
Field(
  label?: string,
  value: string,
  placeholder?: string,
  error?: string,
  helper?: string,
  secure?: bool,
  search?: bool,
  leading?: IconName,
  trailing?: IconName,
  focused?: bool,
  disabled?: bool,
  onChange: (string) => void
)
```

- 错误态必须同时有颜色和文案，不能只变红；
- 焦点环使用 `focusRingSolid`，2px 实色（L-029）；
- 输入框高度、圆角、内边距来自 token。

**Segmented**

```text
Segmented(
  items: [{ label, icon? }],
  selectedIndex: number,
  variant?: thumb | chips | groove,
  disabledIndices?: number[],
  onSelect: (index) => void
)
```

- `thumb`：12T 的滑动滑块；`chips`：极简的独立 chip；`groove`：N4 的凹槽+物理滑块；
- 三者共享选择状态与键盘/焦点语义，渲染由 material renderer 决定；
- 不可用项保留位置并置灰（L-095）。

**MenuRow**

```text
MenuRow(
  icon?: IconName,
  label: string,
  shortcut?: string,
  danger?: bool,
  disabled?: bool,
  disabledReason?: string,
  onClick: () => void
)
```

- 禁用时置灰并吞掉点击，不能可点但无反应（L-091）；
- hover 只改背景色，不做位移/缩放。

**BottomBar**

```text
BottomBar(
  items: [{ label, icon, badge? }],
  selected: string,
  onSelect: (id) => void
)
```

- tab 项由页面传入，组件不关心 `MobileTab`/`MinimalTab` 的 IA 差异；
- 安全区由页面壳处理，组件只负责栏体与选中态。

### 6.3 状态与交互

- 所有交互态（hover/pressed/focus/disabled/selected/loading）必须在组件契约中显式定义；
- 布局稳定性遵循 L-028：条件显隐用显式 Key + collapse transition；高度变化用 height-follow；文本变化用 text-swap；
- 动效遵循 L-029 与 `ui-spec/motion`：整数像素、≤120ms 的 hover、`ReduceMotion` 统一降级；
- 焦点态必须可见；键盘操作、屏幕阅读器标签由组件提供默认值，页面可覆盖。

### 6.4 文案、图标、无障碍

- **文案**：组件只接收字符串，不调用 `tr()`/`L10n.t`；避免共享层依赖 `main` 或触发 i18n 门禁。
- **图标**：组件接收平台图标标识（桌面 `icons.Name`，Android `ImageVector`/`DeskIcon`，iOS `DeskIcon`）；页面禁止内联 SVG。
- **无障碍**：按钮/输入/开关提供 label、role、state；禁用态提供原因；对比度满足现有 N4 token 测试标准。

### 6.5 主题切换

- `ThemeStyle` 只在根 `ThemeProvider` 解析并注入；
- 组件只读当前 `ThemeStyle`，不读 `themePreset`；
- 主题切换时页面壳可以整树替换，但组件内部状态不应因主题切换被重置；需要保留的状态放在页面层并提供稳定 key；
- `presetOverrideActive`、账号同步、自动 light 模式等现有逻辑不变。

---

## 7. 各端落地设计

### 7.1 桌面（Go + MyGo）

**新增 `ThemeStyle`（`internal/ui/desktop/styles`，PR 2 已实现）**

```go
type ThemeStyle interface {
    ID() string
    Dark() bool
    Color(role ColorRole) ui.Color
    FontSize(role TextRole) float32
    FontWeight(role TextRole) int
    Space(role SpaceRole) float32
    Radius(role RadiusRole) float32
    Tone(tone Tone) TonePalette
    ApplySurface(el ui.Element, role SurfaceRole, state SurfaceState) ui.Element
}
```

> 实现说明：最终接口直接暴露 `ApplySurface(el, ...)`，没有引入 `SurfaceStyle`/`Material`/`MotionProfile` 结构。MyGo 的材质由元素级方法（`LinearGradient`/`BorderLinearGradient`/`Shadow`/`InsetShadow`）组合，N4 适配器必须原样复用现有 `styles.ApplySurface` 才能保证像素不变；扁平适配器用 `FlatSurfaceStyle` 数据描述同一组语义表面。`MaterialKind`/`MotionProfile` 留到确有组件需要分主题动效时再加。

**适配器**

- `N4Theme(tok styles.Tokens) ThemeStyle`：语义角色映射到现有 `Tokens`，`ApplySurface` 委托给现有 `styles.ApplySurface`。
- `NewFlatTheme(spec FlatThemeSpec) ThemeStyle`：数据驱动；`FlatSurfaceStyle` 描述纯色填充、描边、hover 覆盖和可选阴影。

**共享 kit（`internal/ui/desktop/kit/theme`）**

> 放在 `kit/theme` 子包，避免与现有 `kit.Card`/`kit.StatusPill` 等 N4 包装函数重名；现有 `kit` 函数签名保持不变。

```go
func Button(c *ui.Context, st styles.ThemeStyle, label string, variant ButtonVariant, opts ButtonOpts, onClick func()) ui.Element
func Card(c *ui.Context, st styles.ThemeStyle, variant CardVariant, opts CardOpts, fn func()) ui.Element
func Field(c *ui.Context, st styles.ThemeStyle, value string, opts TextFieldOpts) ui.Element
func Segmented(c *ui.Context, st styles.ThemeStyle, items []SegmentItem, activeIdx int, opts SegmentedOpts) ui.Element
func StatusPill(c *ui.Context, st styles.ThemeStyle, text string, tone styles.Tone, withDot bool) ui.Element
func MenuRow(c *ui.Context, st styles.ThemeStyle, opts MenuRowOpts)
```

现有 N4 函数保留为薄包装：

```go
func PrimaryButton(c *ui.Context, tok styles.Tokens, label string, opts ButtonOpts, onClick func()) ui.Element {
    return theme.Button(c, styles.N4Theme(tok), label, theme.ButtonPrimary, opts, onClick)
}
```

PR 2 验收结果：`DESKPEER_UI_SNAPSHOT_DIR` 快照（light/dark，覆盖 Button/Card/Hero/Groove/GrooveRow/Field/Segmented/StatusPill/MenuRow）与改造前逐字节一致；`go test ./...`、`go vet ./...`、`go test ./internal/repoguard` 通过。

### 7.2 Android（Compose）

**新增 `ui/design`（位于 `ui/n4` 之外）**

```kotlin
@Immutable
data class ThemeStyle(
    val id: String,
    val dark: Boolean,
    val material: MaterialKind,
    val colors: ThemeColors,
    val typography: ThemeTypography,
    val spacing: ThemeSpacing,
    val radii: ThemeRadii,
    val surfaces: Map<SurfaceRole, SurfaceStyle>,
    val components: ComponentStyles,
    val motion: ThemeMotion,
)

val LocalThemeStyle = staticCompositionLocalOf<ThemeStyle> {
    error("ThemeStyle not provided")
}

@Composable
fun DeskPeerTheme(preset: String, colorMode: String, content: @Composable () -> Unit) {
    val style = remember(preset, colorMode) { ThemeRegistry.resolve(preset, colorMode) }
    CompositionLocalProvider(LocalThemeStyle provides style) {
        MaterialTheme(...) { content() }
    }
}
```

**材质渲染**

```kotlin
@Composable
fun ThemeSurface(
    role: SurfaceRole,
    state: SurfaceState,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    // material 分支集中在 design 层，不散落在页面
    val style = LocalThemeStyle.current
    when (style.material) {
        MaterialKind.Flat -> FlatSurface(style, role, state, modifier, content)
        MaterialKind.Ceramic -> CeramicSurface(style, role, state, modifier, content)
    }
}
```

- `FlatSurface`：纯色、边框、轻阴影；
- `CeramicSurface`：渐变、倒角、多层阴影、specular（复用/迁移现有 N4 绘制逻辑）；
- 页面只调用 `DeskButton`/`DeskCard`/`DeskField`，不直接调用 `N4PrimaryButton`（迁移期可用包装）。

**兼容包装**

```kotlin
@Composable
fun N4PrimaryButton(text: String, onClick: () -> Unit, ...) {
    DeskButton(text = text, variant = ButtonVariant.Primary, onClick = onClick, ...)
}
```

`ProvideN4Theme` 继续提供 `LocalN4Palette`，同时提供 `LocalThemeStyle`，避免 N4 页面一次性迁移。

### 7.3 iOS（SwiftUI）

**新增 `UI/Design`**

```swift
public struct ThemeStyle: Sendable {
    public let id: String
    public let dark: Bool
    public let material: MaterialKind
    public let colors: ThemeColors
    public let typography: ThemeTypography
    public let spacing: ThemeSpacing
    public let radii: ThemeRadii
    public let surfaces: [SurfaceRole: SurfaceStyle]
    public let components: ComponentStyles
    public let motion: ThemeMotion
}

private struct ThemeStyleKey: EnvironmentKey {
    static let defaultValue: ThemeStyle = .preview12T
}

extension EnvironmentValues {
    var themeStyle: ThemeStyle {
        get { self[ThemeStyleKey.self] }
        set { self[ThemeStyleKey.self] = newValue }
    }
}
```

**材质渲染**

```swift
struct ThemeSurface<Content: View>: View {
    @Environment(\.themeStyle) private var theme
    let role: SurfaceRole
    let state: SurfaceState
    @ViewBuilder let content: () -> Content

    var body: some View {
        switch theme.surfaces[role] {
        case .flat(let style)?:
            FlatSurface(style: style, state: state) { content() }
        case .ceramic(let style)?:
            CeramicSurface(style: style, state: state) { content() }
        case nil:
            EmptyView()
        }
    }
}
```

- `DeskButton`、`DeskCard`、`DeskField` 等共享组件只读 `themeStyle`；
- 现有 `N4PrimaryButton` 等保留为包装，保证 N4 页面零改动；
- `DeskPeerPalette`/`N4Palette` 保留为数据源，由根视图映射成 `ThemeStyle`。

---

## 8. 目录与包边界

### 8.1 桌面

```text
internal/ui/desktop/
├── styles/
│   ├── theme.go             # ThemeStyle 接口、语义角色、SurfaceState
│   ├── theme_flat.go        # FlatThemeSpec / flatTheme 适配器
│   ├── theme_n4.go          # N4Theme 适配器
│   ├── palette.go           # 现有 N4 ApplySurface/Tone
│   └── tokens_gen.go        # N4 生成 token
├── kit/
│   ├── theme/               # 共享组件（PR 2 已完成 6 个）
│   │   ├── types.go
│   │   ├── button.go
│   │   ├── card.go
│   │   ├── field.go
│   │   ├── segmented.go
│   │   ├── status.go
│   │   └── menu.go
│   ├── actions.go           # N4 包装：Primary/Keycap/Danger/Segmented + IconKeycap
│   ├── surface.go           # N4 包装：Card/Hero/Groove/GrooveRow + 其余表面
│   ├── inputs.go            # N4 包装：TextField + 其余输入控件
│   ├── data.go              # N4 包装：StatusPill + 其余数据组件
│   └── shell.go             # N4 包装：SidebarNavItem + 其余壳层
├── icons/
└── motion/
```

约束：

- `internal/ui/desktop` 继续禁止 import 任何业务包；
- 共享组件只接收 props/回调/字符串；
- 每个文件 ≤400 行、函数 ≤150 行；按组件拆文件。

### 8.2 Android

```text
android/.../ui/
├── design/
│   ├── ThemeStyle.kt
│   ├── ThemeProvider.kt
│   ├── tokens/              # 各 preset 生成 token
│   ├── components/
│   │   ├── DeskButton.kt
│   │   ├── DeskCard.kt
│   │   ├── DeskField.kt
│   │   ├── DeskSegmented.kt
│   │   ├── DeskToggleRow.kt
│   │   ├── DeskStatusPill.kt
│   │   ├── DeskListRow.kt
│   │   ├── DeskMenuRow.kt
│   │   ├── DeskBottomBar.kt
│   │   ├── DeskModal.kt
│   │   └── DeskToast.kt
│   └── surface/
│       ├── FlatSurface.kt
│       └── CeramicSurface.kt
├── n4/                      # 现有 N4 页面与兼容包装
├── minimal/                 # 现有极简页面
└── screens/                 # 现有 12T 页面
```

### 8.3 iOS

```text
ios/DeskPeerApp/UI/
├── Design/
│   ├── ThemeStyle.swift
│   ├── ThemeEnvironment.swift
│   ├── Tokens/
│   ├── Components/
│   │   ├── DeskButton.swift
│   │   ├── DeskCard.swift
│   │   ├── DeskField.swift
│   │   ├── DeskSegmented.swift
│   │   ├── DeskToggleRow.swift
│   │   ├── DeskStatusPill.swift
│   │   ├── DeskListRow.swift
│   │   ├── DeskMenuRow.swift
│   │   ├── DeskBottomBar.swift
│   │   ├── DeskModal.swift
│   │   └── DeskToast.swift
│   └── Surfaces/
│       ├── FlatSurface.swift
│       └── CeramicSurface.swift
├── N4/                      # 现有 N4 页面与兼容包装
├── Minimal/                 # 现有极简页面
└── ../Views/                # 现有 12T 页面
```

### 8.4 门禁调整

在 `internal/repoguard/ui_architecture_test.go` 增加：

1. **`TestUISpecGeneratedFilesInSync` 扩展**：覆盖所有 preset 与所有输出路径；
2. **`TestUISpecPresetParity`**：三套 preset 的必需 token + component key 完全对齐；
3. **`TestDesignSystemDirectoriesClean`**：`ui/design`、`UI/Design` 纳入 400 行与裸色值检查；
4. **`TestNoThemeBranchesInDesignSystem`**：共享组件目录禁止出现 `themePreset`、`isN4`、`isMinimal`、`presetId` 条件分支；
5. **`TestSharedComponentsDoNotImportBusiness`**：移动端 design 层禁止 import `n4`、`screens`、`minimal`；桌面沿用现有禁令。

这些检查是「以后不会漏」的自动化保障，不是可选项。

---

## 9. 迁移计划（PR 拆分）

| PR | 范围 | 视觉变化 | 风险 | 验收 |
|---|---|---|---|---|
| 1 | 本文档 | 无 | 低 | 设计评审通过 |
| 2 | 桌面 `ThemeStyle` + 6 个基础组件 + N4 包装 | N4 不变 | 中 | N4 像素对比、headless 测试 |
| 3 | `ui-spec` 多 preset schema、12T/极简 token、生成器与门禁 | 无 | 中高 | `-check`、preset parity、生成测试 |
| 4 | 桌面 12T/极简叶子组件迁移 | 仅声明内的调整 | 中 | 三主题 gallery、三端测试 |
| 5 | Android `ui/design` + 12T/极简叶子组件迁移 | 仅声明内的调整 | 中 | 单测、lint、截图/真机走查 |
| 6 | iOS `UI/Design` + 12T/极简叶子组件迁移 | 仅声明内的调整 | 中 | `swift test`、`xcodebuild`、截图 |
| 7 | N4 移动端包装迁移到共享组件 | N4 不变 | 中高 | N4 前后截图对比 |
| 8+ | 共享 section：连接单、设置区块、终端头、文件顶栏 | 按 PR 声明 | 高 | 每个 section 的 3×2 矩阵 |

阶段映射：Phase 0 = PR 1；Phase 1 = PR 2–4；Phase 2 = PR 5–7；Phase 3 = PR 8+。

顺序理由：

- 桌面 `kit` 已经是零业务、token 注入式，最适合做试点；
- `ui-spec` 多 preset 是独立基础设施 PR，可与桌面试点并行；
- 12T/极简先统一，因为极简本来就复用大量 12T 页面；
- N4 最后迁移，用包装层保证视觉不变；
- 会话/终端/文件管理放最后，因为文件大、回归风险高。

---

## 10. 测试与验收

### 10.1 自动化

- **桌面**：
  - `go test ./...`、`go vet ./...`、`go test ./internal/repoguard`；
  - `internal/ui/desktop/kit` 为每个组件渲染三套主题 × 浅/深，使用现有 headless `ui.Tester` / `tt.Image()` 做像素或尺寸断言；
  - N4 包装层做「迁移前后图像一致」断言。
- **Android**：
  - `testDebugUnitTest`、`lintDebug`；
  - `ThemeStyle`/token 解析单测；
  - 组件 gallery 的 Compose UI 测试（可先在 `androidTest` 中做关键组件）；
  - 截图回归暂不强制引入新依赖，先用 gallery + 真机截图。
- **iOS**：
  - `swift test`、`xcodebuild`；
  - `ThemeStyle`/token 解析单测；
  - `ThemeGalleryView`（launch argument 打开）做人工截图；
  - 暂不新增 UI test target，避免扩大工程改动。

### 10.2 视觉验收矩阵

- 平台：桌面 / Android / iOS；
- 主题：12T / N4 / 极简；
- 模式：浅色 / 深色；
- 共 18 个组合；每个 PR 只要求覆盖受影响页面/组件，但组件 gallery 必须覆盖全部 18 个组合。

验收结果（2026-12-11，本 PR）：

- 桌面 6 组合：`DESKPEER_UI_SNAPSHOT_DIR` headless 快照；N4 由既有 `TestSnapshotN4Components` 覆盖，12T/极简由新增 `internal/ui/desktop/kit/theme/snapshot_test.go` 的 `TestSnapshotFlatThemes` 覆盖。
- Android 6 组合：新增仪器化测试 `ThemeGalleryVisualTest`，在 Android 16 模拟器（1080×1920 @420dpi）上为每个组合截取 top/middle/bottom 三屏，共 18 张；`connectedDebugAndroidTest` 1/1 通过。
- iOS 6 组合：`ThemeGalleryView` 经临时 Mac Catalyst 宿主真窗口 `UIWindow.drawHierarchy` 截图，每个组合 top/middle/bottom 三屏，共 18 张；`ImageRenderer` 离屏模式无法正确渲染 UIKit `TextField`，故改用真窗口。`ThemeGalleryView` 增加 `scrollToBottom`/`scrollToMiddle`/`scrollable` 验收钩子，`DeskPeerApp` 增加 `--theme-gallery` 等启动参数。
- 人工复核三端各主题浅/深色下按钮、卡片、输入框、分段、状态胶囊、菜单行与底栏渲染一致、无裁切；截图仅为本机验收产物，不入库。
- 范围说明：视觉验收在模拟器/离屏宿主完成，未覆盖真机；iOS 因本机未安装模拟器 runtime，使用 Catalyst 宿主。

### 10.3 完成标准

- 共享组件中没有 `themePreset`/`isN4`/`isMinimal` 分支；
- 页面中没有裸色值/裸 SVG/裸阴影/裸动效（按现有门禁范围逐步扩大）；
- 三套 preset 的 component key 完全对齐；
- N4 包装迁移前后视觉一致（PR 2 / PR 7）；
- 12T/极简迁移前后视觉一致，除非 PR 明确声明调整；
- 所有现有测试与门禁通过；
- 主题 ID、服务端同步、`presetOverrideActive` 行为不变。

---

## 11. 风险与开放问题

### 11.1 风险

| 风险 | 影响 | 缓解 |
|---|---|---|
| 视觉回归 | 中高 | N4 先包装后迁移；组件 gallery；前后截图 |
| `ui-spec` schema 改动被拒 | 中 | 独立 PR；先加兼容层；与维护者提前确认 |
| 400/150 行门禁 | 中 | 按组件拆文件；先拆大文件 |
| 移动端 design 层失去门禁 | 中 | 新增 `TestDesignSystemDirectoriesClean` |
| 主题切换丢状态 | 中 | 主题只在根解析；页面状态用稳定 key |
| 文案/i18n 门禁 | 中 | 组件只接收字符串，不调用 `tr`/`L10n` |
| 会话页回归 | 高 | 会话/终端/文件管理放最后；逐组件迁移 |

### 11.2 开放问题

1. `ui-spec` 是否接受多 preset schema，还是保持每个主题一个独立 JSON + manifest？
2. 12T/极简的 token 先手写适配器，还是直接进入生成链？
3. 12T/极简是否需要高对比度 token？如果需要，`surfaces`/`shadows` 也要补高对比度维度。
4. 移动端共享目录命名用 `ui/design` / `UI/Design`，还是 `ui/kit` / `UI/Kit`？
5. 首批试点页面选设置/登录（低风险）还是设备列表（收益更高）？
6. 极简的页面壳是否逐步并入 12T 的页面壳？建议按页面单独决策，Home 可保留变体。

---

## 12. 实施记录（2026-12-11）

### 12.1 PR 2（已完成）

- 新增桌面 `styles.ThemeStyle` 语义接口，`N4Theme` 委托现有 `ApplySurface`，`NewFlatTheme` 提供数据驱动的 flat 渲染。
- 新增 `kit/theme` 的 `Button`、`Card`、`Field`、`Segmented`、`StatusPill`、`MenuRow`；N4 旧函数改为薄包装，N4 light/dark 快照逐字节一致。

### 12.2 PR 3（已完成）

- `ui-spec` schema 接受 `schemaVersion` 1/2；`material=flat` 的 preset 使用 `flatSurfaces`，不再要求 `surfaces`/`chamfers`/`brandGinkgo`。
- 新增 `ui-spec/styles/12t-tokens.json` 与 `minimal-tokens.json`，覆盖语义颜色、字号/字重、间距/圆角、11 个 flat surface 与高对比度颜色。
- `LoadAndValidate` 扫描 `ui-spec/styles/*-tokens.json`，陶瓷 preset 仍加载为 `Bundle.Styles`，flat preset 按 ID 排序进入 `Bundle.Flat`。
- 生成器新增：
  - Go：`internal/ui/desktop/styles/tokens_12t_gen.go`、`tokens_minimal_gen.go`，导出 `TwelveTTheme(dark, highContrast)`、`MinimalTheme(dark, highContrast)`；
  - Android：`ui/design/tokens/TwelveTTokensGen.kt`、`MinimalTokensGen.kt`；
  - iOS：`UI/Design/Tokens/TwelveTTokensGen.swift`、`MinimalTokensGen.swift`。
- 新增 `ColorSwitchKnob` 语义角色；`TestLoadAndEmitAllTargets` 覆盖 12 个生成产物，新增 `TestFlatPresetsCoverSemanticRoles`。

### 12.3 PR 4（桌面，已完成）

- 第二批共享组件：`ToggleSwitch`、`ToggleRow`、`ListRow`、`BottomBar`、`Modal`、`Toast`；N4 的 `kit.ToggleSwitch`、`ToggleRow`、`ListRow`、`BottomDock`、`ModalOverlay`、`ToastOverlay` 改为薄包装。
- `kit/theme.BackdropColor` 按 `ThemeStyle.Dark()` 复用 N4 的 0.42/0.68 遮罩透明度；N4 快照仍逐字节一致。
- 新增 `palette.themeStyle` 适配器与 `app.currentThemeStyle`，12T/极简 palette 可渲染共享组件；`elevatedCard` 已迁移到 `theme.Card`，桌面 `cmd/deskpeer` 测试通过。
- `Button` 增加字体/图标/内边距/宽度/前景覆盖、`NoHoverPose`、`NoDisabledOpacity` 与 pressed 表面；`primaryButton`、`secondaryButton`、`toolbarButton`、`toolbarIconButton` 已迁移，12T 的 36/34/28 高度、12/12.5 字号、15px 图标、hover/pressed 颜色与“hover 不缩放”行为保持不变。
- 新增 `ColorSwitchKnob`、`RoleSecondary`、`RoleGhost` 语义角色与 `FlatSurfaceStyle.PressedBackground`，生成器同步输出 pressed token；N4 快照仍逐字节一致。
- 第二批桌面叶子迁移（12T/极简走共享 kit，N4 保留 legacy 分支以保证陶瓷质感）：
  - `sessionToolButton`（约 50 处调用）、`dangerButton`、`filterChip`、`errorBanner`、`flatSegmented`（21 处）迁移到 `theme.Button` / `theme.Card` / `theme.Segmented`；新增 `ButtonTool`、`ButtonChip`、`CardDanger` 变体与 `ButtonOpts`/`SegmentedOpts` 几何、前景、边框、pressed 覆盖。
  - 主机浮层 `hostOverlayActionButton`、`hostOverlayIconButton` 迁移到 `theme.Button`；后者使用 `IconOnly` + `NoPadding` 保持 32×32 命中区与 16px 图标。
  - `cmd/deskpeer/components_legacy_12t.go` 保留原 12T 渲染函数，供 N4 分支与像素对照测试使用；`components.go` 从 988 行降到 819 行（上限 940）。
  - 新增 `TestFlatLeavesMatchLegacyRendering`：对上述叶子的 normal/hover/pressed/disabled 状态做共享组件与 legacy 渲染的逐像素比较，全部一致；N4 light/dark 快照仍逐字节一致。
- 第三批桌面叶子迁移：
  - `textInputField`、`passwordInputField`、`craftedSearchFieldFocus` 迁移到 `theme.Field`：Field 增加 `Value` 绑定、`AfterChange`（掩码格式化与光标恢复）、`SelectionCaret/SelectionPending`、图标/内边距/圆角/边框/焦点光晕/错误光晕、密码显隐按钮与 trailing 控件覆盖。
  - `compactToggleRowDisabled`、`compactToggleSwitch` 与 session toolbar 的开关胶囊迁移到 `theme.ToggleRow` / `theme.SwitchPill`；新增开关胶囊的 on/off 背景、边框、knob、禁用态“显示为关”等覆盖。
  - `toastOverlay` 迁移到 `theme.Toast`：支持动画 key、顶部偏移、最大宽度、内边距/圆角、精确背景/边框/阴影、圆点与文字样式覆盖。
  - 新增测试同样覆盖 normal/masked/shown 密码框、搜索框（空/有查询）、开关胶囊 on/off/disabled、开关行与三种 toast 色调；全部与 legacy 逐像素一致。
- 第四批桌面叶子迁移：
  - 新增共享 `Badge`（状态/徽标胶囊，支持前后内边距、边框显隐、单行/截断、leading 装饰与数值动画）与 `NavTab`（顶部导航标签，支持 matched-geometry 选中底板、徽标与 hover/pressed 覆盖）。
  - `pillBadge`、`rawPillBadge`、`ringStatusBadge`、`updateBadgeButton`、`topNavTab` 迁移到共享组件；`Button` 补充 `Leading`、`Background`/`HoverBackground` 与 `Gap` 覆盖。
  - 新增徽标四色调（浅/深）与三种徽标形态、更新按钮 highlight 两态、导航标签选中/徽标组合的逐像素对照，全部与 legacy 一致。
- 第五批桌面绘制件迁移：
  - 新增共享 `BrandMark`（品牌 logo 方块：背景/边框/圆角比例/图标比例/内高光均可覆盖）与 `IconWell`（固定尺寸图标砖：语义底色、accent 态、图标比例与高对比度边框）。
  - `deskpeerMark`、`iconWell` 在 12T/极简下改为共享组件；N4 保留 legacy 分支。新增浅色/深色与多尺寸、accent 组合的逐像素对照，全部一致。
  - 桌面通用绘制件至此全部进入共享层，`cmd/deskpeer` 仅保留页面私有布局。

### 12.4 PR 5（Android 组件层，已完成）

- 新增 `android/.../ui/design/`：`ThemeStyle` 语义契约（33 个颜色角色、5 个文字角色、间距/圆角、11 个 surface、5 个 tone、material）、`DeskPeerThemeStyle.resolve(preset, dark, highContrast)`、`LocalThemeStyle` 与 `DeskPeerDesignTheme` 提供器。
- 三个 token 适配器：`TwelveTThemeStyle`、`MinimalThemeStyle`、`N4ThemeStyle`；N4 复用 `N4TokensGen` 的渐变/倒角/阴影/镜面高光与既有 N4 几何，12T/极简只读生成 token，不写裸色值。
- 共享组件：`Surface`、`Button`、`Card`、`Field`、`Segmented`、`StatusPill`、`MenuRow`、`ToggleRow`、`ListRow`、`BottomBar`、`Modal`、`Toast`，以及 `ThemeGallery`/`ThemeGalleryPreviews`（6 个 @Preview，覆盖 12T/极简/N4 × 浅/深）。
- `DeskPeerTheme` 根提供器已注入 `DeskPeerDesignTheme`，现有页面无需改动即可读取 `LocalThemeStyle`；现有 N4/minimal/screens 页面与视觉未迁移、未改变。
- 第二批页面叶子迁移：
  - `MinimalCard`、`MinimalStatusPill`、N4 `N4HeroCard`/`N4RaisedCard`/`N4StatusPill`、12T `StatusPill` 改为共享 `Card`/`StatusPill` 的薄包装，用显式调色板参数保持原视觉。
  - `Card` 增加 `fill`、`borderColor`、`fillWidth`、`showRipple`、`showFocusRing`、`contentModifier` 迁移覆盖；`StatusPill` 增加前景/背景/边框/圆点/间距/字重覆盖。
  - `Surface` 绘制顺序修正为 fill → content → inset → specular，与 N4 kit 一致。
- 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest`（307 个测试、0 失败；一次 `NatProbeTest` 偶发失败重跑通过）、`:app:lintDebug` 通过。
- 第三批 Android 控件迁移：
  - `Button` 增加 `minHeight`、文字角色、图标尺寸/间距、loading 尺寸、禁用透明度、外部 `InteractionSource` 与按压阴影插值；`themeSurface` 支持按压阴影动画与独立 `themeShadow`；`Segmented` 改为滑动拇指并支持 inactive 颜色与动画覆盖；`ToggleSwitch` 公开并支持表面/旋钮/边框/阴影/动画覆盖，`ToggleRow` 增加无表面模式、内边距与文字样式覆盖。
  - `N4PrimaryButton`/`N4SecondaryButton` 迁移为共享 `Button` 薄包装，保留 N4 弹性按压、触感、阴影收紧与 0.42 禁用透明度；`N4SegmentedRow` 迁移到共享 `Segmented`（N4 弹簧、haptic、textMuted 未选中色）；`N4ToggleSwitch`/`N4ToggleRow` 迁移到共享 `ToggleSwitch`/`ToggleRow`（onStage 调色板、groove inset、knob 阴影与弹簧）；`N4TextField` 迁移到共享 `Field`（trailing icon、可视变换、键盘参数、N4 焦点/错误边框与 46dp 高度）。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest` 与 `:app:lintDebug` 通过。
- 第四批 Android 极简与 N4 收尾迁移：
  - 新增共享 `Slider`：语义 surface 默认配方、可覆盖轨道/活动段/刻度/拇指颜色与渐变、拇指半径动画、按压/拖动/点击与进度无障碍语义。
  - `BottomBar` 增加悬浮/贴底两种布局、容器与选中药丸表面覆盖、滑动脉丸动画、分隔线、选中/未选中颜色与字重、图标尺寸与单元格几何覆盖；共享 `Button` 增加 `surfaceOverride`/`foregroundColor`/`iconOnly`/`contentDescription`/`role`/`isSelected` 与 inline loading。
  - `MinimalPillButton`/`MinimalIconButton`/`MinimalChip`/`MinimalQuickChip`/`MinimalTextField`/`MinimalBottomBar` 全部改为共享组件薄包装；`N4Slider`/`N4BottomBar` 改为共享 `Slider`/`BottomBar` 薄包装（N4 倒角、阴影、弹簧与 canvas 背景由 wrapper 覆盖）。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest` 与 `:app:lintDebug` 通过。
- 第五批 Android 页面层直调（N4 卡片）：
  - 共享 `Card` 的 `theme` 参数默认读取 `LocalThemeStyle.current`，页面不再自行解析 `DeskPeerThemeStyle` 即可直调。
  - 删除 `N4HeroCard`/`N4RaisedCard` 包装；N4 页面与 `MainActivity` 锁屏共 16 处改为 `Card(variant = Hero/Base, padding = ..., gap = 0.dp)` 直调，`animateSize` 站点用 `contentModifier = Modifier.animateContentSize(N4Motion.softSpring(reduced))` 保留展开动画。
  - 验证：`bash gradlew :app:compileDebugKotlin` 通过；完整测试/lint 在批次末尾统一执行。
- 第六批 Android 页面层直调（N4 按钮与分组标题）：
  - 新增 Android 组件配方 `ButtonRecipe`/`SectionLabelRecipe`/`ThemeComponentRecipes`，`ThemeStyle` 增加 `components` 字段并给默认空配方；N4 适配器拆出 `N4ThemeComponents.kt`，承载 48/46dp 最小高度、S4/S3 内边距、TextBase SemiBold、18/17 图标、0.42 禁用透明度、0.985 缩放 + 1.5dp 下沉按压缩放、snappy 弹簧、主按钮触感与按压缩影。
  - 共享 `Button` 的几何/文字/动效参数改为可空并由配方回退，新增配方驱动的按压缩放/位移、轻触反馈、禁用时隐藏阴影与 `LocalThemeStyle` 默认主题；新增共享 `SectionLabel`，配方承载字号/字重与内边距。
  - 删除 `N4PrimaryButton`/`N4SecondaryButton`/`N4SectionLabel` 包装；19 个文件（含 `MainActivity` 锁屏）约 99 处改为 `DesignButton`/`DesignSectionLabel` 直调，`enabled` 转为 `disabled = !(...)`，`danger = true` 转为 `ButtonVariant.Danger`。
  - 验证：`bash gradlew :app:compileDebugKotlin` 通过；完整测试/lint 在批次末尾统一执行。
- 第七批 Android 页面层直调（N4 状态胶囊）：
  - 新增 `StatusPillRecipe`（水平/垂直内边距、圆点间距/尺寸、字重、前景描边透明度）并纳入 `ThemeComponentRecipes`；共享 `StatusPill` 的 `theme` 默认读取 `LocalThemeStyle.current`，几何/描边参数改为配方回退。
  - N4 适配器下发 S3 内边距、6/7dp 圆点、SemiBold 字重与 0.22f 前景描边；删除 `N4StatusPill`，24 个页面共 33 处改为 `DesignStatusPill` 直调，无 `dotColor` 的站点显式 `dot = false` 保持原无圆点外观。
  - 验证：`bash gradlew :app:compileDebugKotlin` 通过；完整测试/lint 在批次末尾统一执行。
- 第八批 Android 页面层直调（N4 分段控件）：
  - 新增 `SegmentedRecipe`（高度、全宽、未选中颜色、选择弹簧、轻触反馈）并纳入 `ThemeComponentRecipes`；共享 `Segmented` 的 `theme` 默认读取 `LocalThemeStyle.current`，`height`/`fullWidth` 改为配方回退，选择动画由配方弹簧 + 减弱动效驱动，选中项变化时按配方触发轻触反馈。
  - N4 适配器下发 44dp 高度、textMuted 未选中色、snappy 选择弹簧与触感；删除 `N4SegmentedRow`，12 个页面 16 处改为 `DesignSegmented` 直调，字符串列表统一包装为 `SegmentItem(label = ...)`。
  - 验证：`bash gradlew :app:compileDebugKotlin` 通过；完整测试/lint 在批次末尾统一执行。
- 第九批 Android 页面层直调（N4 输入框）：
  - 新增 `FieldRecipe`（最小高度、标签间距/缩进、纵向内边距、错误边框宽度、禁用文字色、焦点表面，以及空白标签与占位符回退开关）并纳入 `ThemeComponentRecipes`；N4 groove 焦点表面抽成 `N4ThemeStyle.focusedGrooveSurface`，与配方共用同一倒角与宽度；共享 `Field` 的 `theme` 默认读取 `LocalThemeStyle.current`，上述参数改为配方回退，并在 N4 下把空白标签视为 null、占位符回退到标签。
  - N4 适配器下发 0dp 最小高度、5dp 标签间距、2dp 标签缩进、11dp 纵向内边距、focusWidth 错误边框、textMuted 禁用色与 chamferFocus 焦点表面；删除 `N4TextField`，9 个页面 22 处改为 `DesignField` 直调（`onValueChange`→`onChange`、`isError`→`hasError`、`enabled = !x`→`disabled = x`，唯一的位置参数调用改为具名参数）。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十批 Android 页面层直调（N4 开关与开关行）：
  - 新增 `ToggleSwitchRecipe`（开/关表面、旋钮颜色/边框/阴影、轨道弹簧、颜色与减弱动效时长、禁用透明度、焦点环、轻触反馈）与 `ToggleRowRecipe`（表面开关、水平内边距、标题/副标题样式、内嵌开关变体），并新增 `ToggleVariant.Standard`/`Stage`；共享 `ToggleSwitch`/`ToggleRow` 的 `theme` 默认读取 `LocalThemeStyle.current`，上述参数改为配方回退，轨道弹簧复用 `pressSpec`，颜色动画按配方区分常速与减弱动效时长，点击时按配方触发轻触反馈。
  - N4 适配器下发标准（obsidian/groove）与舞台（stageAccent/stageRaised）两套开关表面、旋钮/边框/thumbDrop 阴影、520 snappy 弹簧、120/90ms 颜色时长、0.42 禁用透明度、关闭焦点环与轻触反馈；`ToggleRowRecipe` 保留无表面、零水平内边距与 TextBase Medium / TextXs Normal 排版。
  - 删除 `N4ToggleSwitch`/`N4ToggleRow`，4 个页面 8 处改为 `DesignToggleSwitch`/`DesignToggleRow` 直调，4 个舞台开关改用 `DesignToggleVariant.Stage`。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十一批 Android 页面层直调（N4 滑块）：
  - 新增 `SliderRecipe`（`SliderStyle` + 拇指弹簧）与 `SliderVariant.Standard`/`Stage`；共享 `Slider` 的 `theme` 默认读取 `LocalThemeStyle.current`，`style` 改为可空并按配方回退，拇指弹簧按配方走 `pressSpec`（减弱动效下 snap），无配方时保持原 `StiffnessMedium`。
  - N4 适配器下发标准/舞台两套 36dp 高度、6dp 轨道、12dp 内边距、9/11dp 拇指、2dp 拇指环、cardDrop 阴影，以及各自轨道/活动段/刻度/拇指颜色。
  - 删除 `N4Slider` 与整个 `N4Inputs.kt`，2 个页面 2 处改为 `DesignSlider` 直调，舞台滑块改用 `DesignSliderVariant.Stage`。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十二批 Android 页面层直调（N4/极简底栏）：
  - 新增 `BottomBarRecipe`（悬浮/贴底、高度、容器/药丸表面、容器/分隔线/选中/未选中颜色、图标尺寸、标签样式与字重、单元格几何、分隔线/药丸开关、选择弹簧、轻触反馈）并纳入 `ThemeComponentRecipes`；共享 `BottomBar` 的 `theme` 默认读取 `LocalThemeStyle.current`，上述参数改为配方回退，选择弹簧按 `pressSpec` 响应减弱动效，选中项变化时按配方触发轻触反馈。
  - N4 适配器下发悬浮 60dp 底栏、hero/thumb 两套倒角表面与投影、19dp 图标、TextXs SemiBold、5dp 内容内边距与 520 snappy 弹簧；极简适配器下发贴底表面、分隔线、21dp 图标、12sp Medium 标签与 52dp 单元格几何。
  - 删除 `N4BottomBar` 与整个 `N4Controls.kt`，以及 `MinimalBottomBar`；`AppRoot.kt` 的 N4/极简分支改为 `DesignBottomBar` + `BottomBarItem` 直调，保留原 canvas/surface 背景、导航栏安全区与 S4/S2、8/4dp 外边距。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十三批 Android 页面层直调（极简胶囊按钮与状态胶囊）：
  - `ButtonRecipe` 增加 `surface`/`foreground`/`disabledForeground`/`disabledFillAlpha`，共享 `Button` 按配方解析表面与前景，禁用时只给填充叠加透明度而保持文字与整体不褪色。
  - 极简适配器下发 44dp 最小高度、18/10dp 内边距、13sp SemiBold、16dp 图标、7dp 间距、inline loading、0.35 禁用填充透明度与无焦点环；次级按钮表面改为 `surface`/`border` 平铺并保留 textPrimary/textMuted 前景；`StatusPillRecipe` 下发 10dp 横向内边距、5dp 圆点间距、6dp 圆点与 Medium 字重。
  - 删除 `MinimalPillButton`/`MinimalStatusPill`，6 个极简文件 9 处改为 `DesignButton`/`DesignStatusPill` 直调（`filled`→`Primary`/`Secondary`、`enabled`→`disabled = !enabled`）。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十四批 Android 共享 chip（极简 chip 直调）：
  - 新增共享 `Chip` 与 `ChipRecipe`（最小高度、横向/纵向内边距、文字样式、描边宽度、圆角、选中/未选中的填充/描边/前景），配方为空时回退到 accentSoft/accentBorder/accent 与 surfaceAlt/border/textSecondary；`Chip` 复用共享 `Button` 的交互与无障碍语义（`Role.Tab`、selected）。
  - 极简适配器下发 38dp 高度、12/8dp 内边距、12sp SemiBold、1dp 描边、pill 圆角与四组选中/未选中颜色；删除 `MinimalChip`，3 个极简页面 15 处改为 `DesignChip` 直调。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十五批 Android 页面层直调（极简卡片/图标按钮/输入框）：
  - 新增 `CardRecipe` 与 `cardBase` 配方槽（内边距、间距、圆角、填充/描边、全宽、水波纹、焦点环），共享 `Card` 仅在 Base 变体读取配方并按配方回退；`Button` 显式传入 `height` 时不再应用配方 `minHeight`，让图标按钮可固定 38dp。
  - `FieldRecipe` 增加文字/占位样式与横向内容内边距，共享 `Field` 按配方回退；极简适配器下发卡片 16dp 圆角/零间距/水波纹/无焦点环，输入框 56dp 高度、16dp 内边距、15/14sp 排版、textMuted 禁用色与 accent 焦点描边。
  - 删除 `MinimalCard`/`MinimalIconButton`/`MinimalTextField`，5 个极简文件 16 处改为 `DesignCard`/`DesignButton`/`DesignField` 直调（`onValueChange`→`onChange`、`enabled = !x`→`disabled = x`、`isError`→`hasError`）；`MinimalSectionHeader`/`MinimalQuickChip`/`MinimalAvatar`/`MinimalDeviceRow` 保留为极简页面私有布局。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十六批 Android 页面层直调（共享页面背景）：
  - 新增共享 `ScreenBackground`：读取 `LocalThemeStyle.current` 的 canvas 色，统一状态栏安全区与可选底部导航栏安全区，替代各主题各自的页面背景壳。
  - 删除 `N4Background`（整个 `N4Surfaces.kt`）与 12T `PaperBackground`；4 个 N4 页面、4 个 12T 页面与 `BootScreen` 共 9 处改为 `DesignScreenBackground` 直调，N4/12T canvas 色与原先 `n4.canvasBg`/`p.bg` 同源。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十七批 Android 页面层直调（12T 主/次按钮）：
  - `ButtonRecipe` 增加 `radius`/`disabledSurface`/`iconTint`，共享 `Button` 支持配方圆角、禁用态独立表面与图标色；12T 适配器下发 48dp 最小高度、16/12dp 内边距、14dp 圆角、14.5sp SemiBold / 14sp Medium、19/18dp 图标、8dp 间距、inline loading、0.985 按压缩放、520 弹簧与 1f 禁用透明度，并给出禁用的 surfaceAlt/textMuted 主按钮表面与 controlBorder 65% 次按钮表面。
  - 删除 `PrimaryActionButton`/`SecondaryActionButton`，13 个文件共 48 处改为 `DesignButton` 直调（`text`→`label`、`enabled = x`→`disabled = !(x)`，位置参数统一转具名）；12T 锁屏原有直调按钮显式 `fullWidth = false` 保持原宽度。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十八批 Android 页面层直调（12T 分组标题）：
  - 12T 适配器下发 `SectionLabelRecipe(paddingStart = 0.dp, paddingBottom = 0.dp)`，保留原包装零缩进、零下边距的排版。
  - 删除 `DeskPeerUi.kt` 中的 12T `SectionLabel`，4 个页面与 `TurnNodeSelector`/`CustomIceCard` 共 6 处改为 `DesignSectionLabel` 直调，位置 `Modifier` 参数统一转具名 `modifier`。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第十九批 Android 页面层直调（12T 状态胶囊）：
  - 共享 `StatusPill` 新增单色 `tint`：按配方透明度派生背景（0.14）与描边（0.35），内部用 120ms 颜色补间承接原包装的反馈动画；`StatusPillRecipe` 增加 `labelLineHeight`/`labelSoftWrap`/`tintBackgroundAlpha`/`tintBorderAlpha`。
  - 12T 适配器下发 10dp 横向内边距、6dp 圆点间距与尺寸、Medium 字重、16sp 行高、禁止软换行与 tint 透明度；删除 `DeskPeerUi.kt` 的 12T `StatusPill`，6 个页面与 `UpdateProxyCard`/`CustomIceCard`/`TurnNodeSelector` 共 13 处改为 `DesignStatusPill(tint = …)` 直调。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第二十批 Android 页面层直调（12T 面板与底栏）：
  - `CardRecipe` 增加 `animateContent`/`contentStiffness`，共享 `Card` 按配方给内容尺寸加无回弹弹簧；12T `cardBase` 配方下发 18dp 内边距/零间距/18dp 圆角/非全宽/无水波纹/无焦点环/260 刚度内容动画。删除 `PaperPanel`，6 个文件 16 处改为 `DesignCard` 直调，3 个高亮面板显式传 `fill = p.surfaceAlt`、`borderColor = p.accentBorder`。
  - `BottomBarRecipe` 增加每项间距、非对称纵向内边距、横向内边距、图标标签间距、水波纹/圆角与下划线指示器（宽高/纵向偏移/颜色）；共享扁平底栏用 `BoxWithConstraints` 绘制可滑动的下划线指示器；`BottomBar` 拆为 `BottomBar.kt`（公共参数与配方解析）与 `BottomBarBars.kt`（悬浮/扁平布局与单元格），单函数均 ≤ 150 行。
  - 12T 底栏配方下发 20dp 图标、12sp Medium 标签、48dp 项高、11/5dp 非对称内边距、4dp 项间距、3dp 图标标签间距、12dp 圆角水波纹与 24×3dp 下划线；删除 `DeskPeerBottomBar`（整个文件），`AppRoot` 12T 分支与 `HomeScreen` 行内底栏改为 `DesignBottomBar` 直调。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第二十一批 Android 页面层直调（12T 描边输入框）：
  - `FieldRecipe` 增加 `outlined`/`outlinedRadius`，共享 `Field` 增加 Material 描边形态：容器/描边/标签/光标/文字颜色全部由语义 token 派生（surfaceAlt、surface、accent、controlBorder、border、danger、textSecondary、textPrimary、textMuted），标签内嵌描边并按配方圆角渲染；配方未开启时保持原 groove 形态。
  - `GrooveField` 与装饰行拆到 `GrooveField.kt`/`GrooveFieldDecoration.kt`，`Field.kt` 只保留公共入口与描边形态，三个文件均 ≤ 400 行、单函数 ≤ 150 行。
  - 12T `field` 配方下发 `outlined = true`、13dp 圆角；删除 `DeskPeerTextField`，8 个文件 23 处改为 `DesignField` 直调（`onValueChange`→`onChange`、`isError`→`hasError`、`enabled`→`disabled`、位置参数转具名）。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。
- 第二十二批 Android 页面层直调（12T 字段错误文案）：
  - 新增共享 `FieldErrorText`（120ms 淡入淡出 + 260 刚度展开/120ms 收起），groove 与描边两种 `Field` 形态统一用它渲染错误文案，正文尺寸与 6dp/4dp 内边距保持原 `FieldError` 视觉。
  - 删除 12T `FieldError`，5 处调用改为给 `DesignField` 传 `error`（`errors.*`、`pinError`、服务器地址错误），错误文案跟随字段组件一起出现/消失，页面不再单独放置。
  - 验证：`bash gradlew :app:compileDebugKotlin :app:testDebugUnitTest :app:lintDebug` 通过（307 个测试、0 失败）；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`go run ./tools/gen-ui-spec -target all -check` 全部通过。

### 12.5 PR 6（iOS 组件层，已完成）

- 新增 `ios/DeskPeerApp/UI/Design/`：`DeskPeerThemeStyle` 契约（33 个颜色角色、文字/间距/圆角、11 个 surface、5 个 tone、组件 recipe）、`DeskPeerSurface` 统一渲染 flat/ceramic、`ThemeMotion`、`ThemeGalleryView`。
- 三个 token 适配器：`ThemeStyleTwelveT`、`ThemeStyleMinimal`、`ThemeStyleN4`；N4 复用 `N4TokensGen` 与既有 N4 kit 的 48/44 按钮高度、13/18/24 圆角、46×26 开关、渐变/倒角/镜面高光配方。
- 11 个共享 SwiftUI 组件：`DeskPeerButton`、`DeskPeerCard`、`DeskPeerField`、`DeskPeerSegmented`、`DeskPeerStatusPill`、`DeskPeerMenuRow`、`DeskPeerToggleRow`、`DeskPeerListRow`、`DeskPeerBottomBarView`、`DeskPeerModal`、`DeskPeerToast`。
- `RootContentView` 已注入 `\.deskPeerThemeStyle` 环境值；现有页面与视觉未迁移、未改变。
- 第二批页面叶子迁移（14 个文件）：
  - `MinimalComponents.swift`（`MinimalCard`/`MinimalPillButton`/`MinimalChip`/`MinimalStatusPill`/`MinimalFieldBox`/`MinimalBottomBar`）、`DeskPeerComponents.swift`（`PaperPanel`/`PrimaryActionButton`/`SecondaryActionButton`/`StatusPill`/`OptionPillChip`/`DeskPeerFieldBox`）、`N4Surfaces.swift`（`N4HeroCard`/`N4RaisedCard`/`N4PrimaryButton`/`N4SecondaryButton`/`N4SegmentedRow`/`N4StatusPill`/`N4BottomBar`）改为共享组件薄包装，仅保留主题配方覆盖。
  - `DeskPeerSurface` 增加 `styleOverride`/`decorOpacity`/`shadowsEnabled`；`DeskPeerButton` 增加 inline/overlay loading、图标/尺寸/前景/表面覆盖、禁用填充透明度与阴影抑制、按压缩放/位移参数；`DeskPeerCard` 增加圆角/表面覆盖与内容裁剪；`DeskPeerStatusPill` 增加字体/颜色/边框/圆点/间距覆盖；`DeskPeerSegmented` 增加禁用透明度、hover 开关与选中动画覆盖；`DeskPeerBottomBarView` 增加每项几何/颜色/分隔线/背景与 matched geometry 覆盖。
  - `ThemeStyle` 增加底栏 recipe；12T 根视图删除私有 `DeskPeerBottomBar` 实现，改用共享底栏并保留安全区表面；`AppTab` 增加 `navigationID` 映射。
- 验证：`xcodebuild -project ios/DeskPeer.xcodeproj -scheme DeskPeer -configuration Debug -destination 'generic/platform=iOS Simulator' -derivedDataPath /tmp/deskpeer-derived-data CODE_SIGNING_ALLOWED=NO build` → `BUILD SUCCEEDED`；`go test ./internal/repoguard` 通过。
- 第三批 iOS N4 输入/开关迁移：
  - 从 `DeskPeerToggleRow` 抽出共享 `DeskPeerToggleSwitch`：支持表面/旋钮颜色/边框/阴影/动画覆盖，以及 `interactive: false` 供整行代管点击；`DeskPeerToggleRow` 改为复用共享开关，删除私有轨道实现。
  - `N4ToggleSwitch` 改为共享开关的薄包装，保留 46×26 轨道、onStage 调色板、20px 旋钮、thumbDrop 阴影、N4 弹簧与轻触反馈；`N4ToggleRow` 复用迁移后的开关。
  - 新增共享 `DeskPeerFieldChrome`（标签 + groove 表面 + 任意内容，支持焦点/错误样式覆盖与内容内边距）；`N4FieldBox` 改为薄包装，用 N4 chamfer 焦点/错误边框覆盖。
  - 验证：xcodebuild `BUILD SUCCEEDED`；`go test ./internal/repoguard` 通过。
- 第四批 iOS 滑块与极简收尾迁移：
  - 新增共享 `DeskPeerSlider` 与 `DeskPeerSliderStyle`：语义 surface 默认配方，支持轨道/活动段/刻度/拇指颜色与渐变覆盖、拇指直径动画与可达性调整。
  - `N4Slider` 改为共享滑块的薄包装，保留 N4 舞台/常规两套调色板、34pt 高度、6pt 轨厚、12pt 边距、蓝环拇指与 cardDrop 阴影。
  - `MinimalIconButton`/`MinimalQuickChip` 改为共享 `DeskPeerButton`/`DeskPeerCard` 薄包装，保留 38pt 圆形图标按钮、16pt 图标与 68pt 快捷瓦片。
  - 新增文件通过 `xcodegen generate` 纳入工程；`xcodebuild` 输出 `BUILD SUCCEEDED`。
- 第五批 iOS 页面层直调（N4 卡片与按钮）：
  - `DeskPeerButtonRecipe` 增加交互配方：最小文字缩放、loading 缩放、禁用隐藏阴影、按压缩放/位移/是否遵循减弱动效、按压弹簧（stiffness/damping）与轻触反馈开关；`DeskPeerMotion.spring` 由配方还原弹簧；`DeskPeerButton` 未显式传参时读取配方，并在 `hapticOnTap` 时触发 light impact。
  - N4 四个按钮配方补齐 48/44 几何与按压配方；删除 `N4HeroCard`/`N4RaisedCard`/`N4PrimaryButton`/`N4SecondaryButton` 及未使用的 `N4TactileButtonStyle`。
  - N4 八个页面文件共 41 处改为 `DeskPeerCard`/`DeskPeerButton` 直调（卡片保留显式 padding，按钮保留 icon/loading/disabled/danger 语义），主题由根环境注入。
  - 验证：`xcodegen generate` + `xcodebuild ... build` → `BUILD SUCCEEDED`。
- 第六批 iOS 页面层直调（N4 分段/状态胶囊/分组标题）：
  - `DeskPeerSegmentedRecipe` 增加 `disabledOpacity`/`highlightOnHover`/`selectionSpring`/`selectionReducedTime`/`hapticOnSelect`；`DeskPeerSegmented` 未显式传参时读取配方，N4 迁移后保留 0.45 禁用透明度、snappy 选择弹簧与轻触反馈。
  - `DeskPeerPillRecipe` 增加 `borderForegroundOpacity`/`spacing`/`fixedSize`；新增共享 `DeskPeerSectionLabel` 与 `DeskPeerSectionLabelRecipe`（caption 600 textMuted、4/4 内边距）。
  - 删除 `N4SegmentedRow`/`N4StatusPill`/`N4SectionLabel` 包装；N4 七个页面文件共 38 处改为 `DeskPeerSegmented`/`DeskPeerStatusPill`/`DeskPeerSectionLabel` 直调。
  - 配方结构体从 `ThemeStyle.swift` 拆到新文件 `ThemeRecipes.swift`，避免 400 行 UI 文件上限（原 415 行）。
  - 验证：`xcodegen generate` + `xcodebuild ... build` → `BUILD SUCCEEDED`；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`gen-ui-spec -check` 全部通过。
- 第七批 iOS 页面层直调（N4 输入框/开关/滑块）：
  - `DeskPeerSurfaceStyle` 增加 `focusBorderGradient`，N4 groove 表面配置 chamfer 焦点环；`DeskPeerFieldRecipe` 增加 `labelGap`，`DeskPeerFieldChrome` 未显式传参时读取配方；删除 `N4FieldBox`，八个 N4 页面共 22 处改为 `DeskPeerFieldChrome` 直调。
  - 新增 `DeskPeerToggleRecipe`（标准/舞台两套轨道与旋钮涂装），`DeskPeerToggleSwitch` 增加 `standard`/`stage` 变体与配方驱动的轻触反馈、snappy 弹簧；`DeskPeerToggleRow` 增加 `plain` 变体（无表面，供卡片内设置行使用），并支持页面传入本地化开/关无障碍值。
  - `DeskPeerSlider` 增加 `standard`/`stage` 变体，配方携带 N4 两套轨道/活动段/刻度/拇指样式；删除 `N4ToggleRow`/`N4ToggleSwitch`/`N4Slider` 与整个 `N4Inputs.swift`，三个开关行、一个舞台开关、三个滑块全部改为共享组件直调。
  - N4 控件配方移到新文件 `ThemeStyleN4Controls.swift`（`ThemeStyleN4.swift` 由 372 行降至 273 行），保持 400 行门禁。
  - 验证：`xcodegen generate` + `xcodebuild ... build` → `BUILD SUCCEEDED`；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`gen-ui-spec -check` 全部通过。
- 第八批 iOS 极简页面直调：
  - 新增共享 `DeskPeerChip` 与 `DeskPeerChipRecipe`（选中/未选中语义色）、`iconButton` 按钮配方；`DeskPeerButtonRecipe` 增加禁用前景、禁用填充透明度、inline loading 与 loadingBox，`DeskPeerSurfaceStyle` 增加 `focusBorder`/`focusBorderWidth`，`DeskPeerFieldRecipe` 增加 `contentMinHeight`，`DeskPeerToggleRow` 增加 `native` 变体（保留系统开关与 accent tint）。
  - 删除 `MinimalCard`/`MinimalPillButton`/`MinimalIconButton`/`MinimalStatusPill`/`MinimalChip`/`MinimalFieldBox`/`MinimalToggleRow`；五个极简页面共 41 处改为 `DeskPeerCard`/`DeskPeerButton`/`DeskPeerChip`/`DeskPeerStatusPill`/`DeskPeerFieldChrome`/`DeskPeerToggleRow` 直调。
  - `MinimalSectionHeader`/`MinimalQuickChip`/`MinimalAvatar`/`MinimalDeviceRow`/`MinimalBottomBar` 保留为极简页面私有布局，不再作为共享组件包装。
  - 验证：`xcodegen generate` + `xcodebuild ... build` → `BUILD SUCCEEDED`；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`gen-ui-spec -check` 全部通过。
- 第九批 iOS 12T 页面直调：
  - `DeskPeerButtonRecipe` 增加 `pressOpacity`/`textSize`/`iconForeground`/`surfaceOverride`/`disabledSurfaceOverride`/`disabledOpacity`；`DeskPeerChipRecipe` 增加实心选中三色、禁用透明度与选择弹簧；`DeskPeerPillRecipe` 增加 tint 背景/描边透明度；`DeskPeerFieldRecipe` 增加 chrome 表面、状态开关、标签前景/缩进、内容字体与纵向内边距；`DeskPeerCard` 增加 `highlighted` 及配方圆角/裁剪；`DeskPeerStatusPill` 增加单色 `tint`。
  - 12T 配方承载原包装全部默认值（48pt 按钮、14.5/14 字号、实心/柔和胶囊、13pt 输入框、18pt 卡片、520/38 snappy 按压弹簧、0.14/0.35 tint 胶囊）。
  - 删除 `PaperPanel`/`PrimaryActionButton`/`SecondaryActionButton`/`StatusPill`/`SectionLabel`/`OptionPillChip`/`DeskPeerFieldBox` 与未使用的 `Tactile12TButtonStyle`；`SettingsView`/`HomeView`/`WelcomeView`/`GuestCodeView`/`UpdateProxyCard`/`UpdatePromptSheet`/`CustomIceSectionView`/`SessionView` 共 8 个页面、约 120 处改为共享组件直调；`BrandLockup` 与 `SessionKindGridPicker` 保留为 12T 页面私有布局。
  - 验证：`xcodegen generate` + `xcodebuild ... build` → `BUILD SUCCEEDED`；`go test ./internal/repoguard -count=1`、`go test ./...`、`go vet ./...`、`gen-ui-spec -check` 全部通过。

### 12.6 待完成

- 页面级（screens）迁移：N4、极简与 12T 页面均已直调共享组件并删除主题包装；N4 仅剩 `N4SessionKindPicker` 页面私有布局，12T/极简仅剩页面私有布局。
- 桌面通用叶子与绘制件已全部迁移（含 `BrandMark`、`IconWell`）；桌面仅剩页面私有布局，无待迁移的通用组件。
- Android N4 通用输入与控件包装已全部直调（含 `N4Slider` 与 `N4BottomBar`，`N4Inputs.kt`/`N4Controls.kt` 已删除）；极简表示层包装已全部收敛（`MinimalPillButton`/`MinimalStatusPill`/`MinimalChip`/`MinimalCard`/`MinimalIconButton`/`MinimalTextField` 已删除，新增共享 `Chip`/`CardRecipe`/`FieldRecipe` 扩展），仅剩 `MinimalSectionHeader`/`MinimalQuickChip`/`MinimalAvatar`/`MinimalDeviceRow` 页面私有布局；页面背景壳已统一为共享 `ScreenBackground`（`N4Background`/`PaperBackground` 已删除）；12T 主/次按钮、分组标题、状态胶囊、面板、底栏、描边输入框与字段错误文案包装已删除并直调共享 `Button`/`SectionLabel`/`StatusPill(tint)`/`Card`/`BottomBar`/`Field(outlined)`；仅剩 `TopBackBar`/`DeskPeerMark`/`BrandLockup`/`BootScreen` 等 12T 应用外壳与 `N4BrandMark`/`N4Stage*` 等 N4 页面私有布局；iOS 侧通用叶子已全部直调。
- 移动端主题包装已全部收敛；本 PR 范围内仅剩页面私有布局与应用外壳，不再有待删除的主题包装。
- 移动端 N4 页面壳与共享 section（PR 8+）。
- 三端 18 组合 gallery 截图验收已完成（方法、产物与范围见 10.2）；Android 新增仪器化 gallery 测试，iOS 仍以启动参数打开 gallery 做人工截图，未新增 UI test target。

---

## 13. 附录：术语

- **ThemeStyle**：主题样式对象，包含语义 token 与 material 描述。
- **Material**：`flat`（纯色/边框/轻阴影）或 `ceramic`（渐变/倒角/多层阴影）。
- **Component recipe**：组件样式配方，引用 token，例如 `button.primary`。
- **Preset parity**：三套主题拥有相同的 token/component key，防止漏主题。
- **页面壳**：Home/Settings/Session 等页面的布局与导航结构，允许按主题保留变体。
