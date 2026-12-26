import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

// Keep in sync with TestLegacyUIFilesDoNotBloat in internal/repoguard/ui_architecture_test.go.
const LEGACY_UI_LINE_CAPS = new Map([
  ['cmd/deskpeer/session_controller.go', 3280],
  ['cmd/deskpeer/devices_view.go', 1085],
  ['cmd/deskpeer/components.go', 940],
  ['cmd/deskpeer/quick_connect_view.go', 740],
  ['cmd/deskpeer/home_view.go', 620],
]);

const MAX_HANDWRITTEN_UI_LINES = 400;

const VERSION_SYNC_FILES = new Set([
  'mygo.json',
  'android/app/build.gradle.kts',
  'internal/server/server.go',
  'internal/buildinfo/version.go',
  'ios/project.yml',
]);

function runGit(cwd, args) {
  return execFileSync('git', args, {
    cwd,
    encoding: 'utf8',
    stdio: ['ignore', 'pipe', 'ignore'],
    maxBuffer: 8 * 1024 * 1024,
  });
}

function defaultReadFile(cwd, relPath) {
  const full = path.join(cwd, relPath);
  if (!fs.existsSync(full)) return null;
  return fs.readFileSync(full, 'utf8');
}

function countNormalizedLines(text) {
  const norm = String(text).replace(/\r\n/g, '\n');
  return norm.split('\n').length;
}

function isHandwrittenN4UIFile(file) {
  if (file.startsWith('cmd/deskpeer/ui_n4/') || file.startsWith('internal/ui/desktop/')) {
    return file.endsWith('.go') && !file.endsWith('_gen.go') && !file.endsWith('_test.go');
  }
  if (file.startsWith('android/app/src/main/java/top/syngnat/deskpeer/ui/n4/')) {
    return file.endsWith('.kt') && !file.endsWith('Gen.kt');
  }
  if (file.startsWith('ios/DeskPeerApp/UI/N4/')) {
    return file.endsWith('.swift') && !file.endsWith('Gen.swift');
  }
  return false;
}

function isGeneratedTokenFile(file) {
  return (
    /^internal\/ui\/desktop\/.+_gen\.go$/.test(file)
    || /^android\/.+Gen\.kt$/.test(file)
    || /^ios\/.+Gen\.swift$/.test(file)
  );
}

function checkVersionSync(cwd, readFile) {
  const violations = [];
  const mygoRaw = readFile(cwd, 'mygo.json');
  if (!mygoRaw) return violations;
  let version = '';
  try {
    version = String(JSON.parse(mygoRaw)?.version || '').trim();
  } catch {
    return ['mygo.json 解析失败，请检查 JSON 语法。'];
  }
  if (!/^\d+\.\d+\.\d+$/.test(version)) {
    return [`mygo.json version="${version}" 不符合 semver X.Y.Z 格式。`];
  }

  const gradle = readFile(cwd, 'android/app/build.gradle.kts') || '';
  const verName = gradle.match(/versionName\s*=\s*"([^"]+)"/)?.[1] || '';
  const verCode = gradle.match(/versionCode\s*=\s*(\d+)/)?.[1] || '';
  if (verName !== version) {
    violations.push(`版本号不同步：android/app/build.gradle.kts versionName="${verName}" != mygo.json "${version}"。`);
  }

  const serverGo = readFile(cwd, 'internal/server/server.go') || '';
  if (!serverGo.includes(`const Version = "${version}"`)) {
    violations.push(`版本号不同步：internal/server/server.go 缺少 const Version = "${version}"。`);
  }

  const buildinfoGo = readFile(cwd, 'internal/buildinfo/version.go') || '';
  if (!buildinfoGo.includes(`const Version = "${version}"`)) {
    violations.push(`版本号不同步：internal/buildinfo/version.go 缺少 const Version = "${version}"。`);
  }

  const iosProj = readFile(cwd, 'ios/project.yml') || '';
  if (!iosProj.includes(`MARKETING_VERSION: "${version}"`)) {
    violations.push(`版本号不同步：ios/project.yml 缺少 MARKETING_VERSION: "${version}"。`);
  }
  if (verCode && !iosProj.includes(`CURRENT_PROJECT_VERSION: "${verCode}"`)) {
    violations.push(`构建号不同步：ios/project.yml 缺少 CURRENT_PROJECT_VERSION: "${verCode}"（需与 Android versionCode 一致）。`);
  }

  const changelog = (readFile(cwd, 'CHANGELOG.md') || '').replace(/\r\n/g, '\n');
  if (!changelog.split('\n').includes(`## ${version}`)) {
    violations.push(`版本号不同步：CHANGELOG.md 缺少 "## ${version}" 小节。`);
  }

  return violations;
}

function checkChangelogTopSection(changelogText) {
  const violations = [];
  const lines = String(changelogText || '').replace(/\r\n/g, '\n').split('\n');
  let inTopVersion = false;
  let inUserSection = false;
  let inTechDetails = false;

  for (let i = 0; i < lines.length; i++) {
    const trimmed = lines[i].trim();
    if (/^## \d+\.\d+\.\d+/.test(trimmed)) {
      if (inTopVersion) break;
      inTopVersion = true;
      inUserSection = false;
      inTechDetails = false;
      continue;
    }
    if (!inTopVersion) continue;
    if (trimmed === '### 中文' || trimmed === '### English') {
      inUserSection = true;
      inTechDetails = false;
      continue;
    }
    if (trimmed.startsWith('#### ')) {
      inTechDetails = /技术细节|Technical Details/i.test(trimmed);
      continue;
    }
    if (trimmed.startsWith('### ')) {
      inUserSection = false;
      inTechDetails = false;
      continue;
    }
    if (!inUserSection || inTechDetails) continue;
    if (!trimmed.startsWith('- ')) continue;

    if (/`[^`]+`/.test(trimmed) || /\b[\w/-]+\.(go|kt|swift)\b/.test(trimmed)) {
      violations.push(
        `CHANGELOG.md 第 ${i + 1} 行用户可见更新摘要包含代码反引号或源码路径；请改写为面向终端用户的平实语言，或将技术细节移至 #### 技术细节 / #### Technical Details。`,
      );
      break;
    }
  }
  return violations;
}

export function checkDiffViolations({ cwd, numstatText, patchText, readFile = defaultReadFile }) {
  const violations = [];
  const changedFiles = new Set();

  for (const line of String(numstatText || '').split(/\r?\n/)) {
    if (!line.trim()) continue;
    const parts = line.split('\t');
    if (parts.length < 3) continue;
    const file = parts[2].replace(/\\/g, '/').trim();
    changedFiles.add(file);
  }

  // 1. ui-spec JSON changed without regenerating token files.
  const uiSpecJsonChanged = [...changedFiles].some(
    (f) => f.startsWith('ui-spec/') && f.endsWith('.json'),
  );
  if (uiSpecJsonChanged && ![...changedFiles].some(isGeneratedTokenFile)) {
    violations.push(
      '修改了 ui-spec/*.json，但未同步重新生成令牌文件；请运行 go run ./tools/gen-ui-spec（含移动端加 -target all）并执行 -check。',
    );
  }

  // 2. Legacy desktop UI bloat caps and N4 400-line file cap.
  for (const file of changedFiles) {
    if (LEGACY_UI_LINE_CAPS.has(file)) {
      const content = readFile(cwd, file);
      if (content !== null) {
        const lines = countNormalizedLines(content);
        const cap = LEGACY_UI_LINE_CAPS.get(file);
        if (lines > cap) {
          violations.push(
            `${file} 达到 ${lines} 行（上限 ${cap} 行，违反 TestLegacyUIFilesDoNotBloat）；请将新逻辑拆出到独立文件或 ui_n4。`,
          );
        }
      }
    }
    if (isHandwrittenN4UIFile(file)) {
      const content = readFile(cwd, file);
      if (content !== null) {
        const lines = countNormalizedLines(content);
        if (lines > MAX_HANDWRITTEN_UI_LINES) {
          violations.push(
            `${file} 达到 ${lines} 行（手写 N4 UI 上限 ${MAX_HANDWRITTEN_UI_LINES} 行，违反 UI 架构门禁）；请拆分模块。`,
          );
        }
      }
    }
  }

  // 3. Release 6-way version sync whenever any version file changed.
  if ([...changedFiles].some((f) => VERSION_SYNC_FILES.has(f))) {
    violations.push(...checkVersionSync(cwd, readFile));
  }

  // 4. Windows FFmpeg build script CRLF invariant.
  if (changedFiles.has('tools/build-ffmpeg-minimal.ps1')) {
    const ps1 = readFile(cwd, 'tools/build-ffmpeg-minimal.ps1');
    if (ps1 !== null && !ps1.includes('\r\n')) {
      violations.push('tools/build-ffmpeg-minimal.ps1 丢失 CRLF 换行符（违反 TestMinimalFFmpegSVTAV1SmokeContracts）。');
    }
  }

  // 5. CHANGELOG.md user-facing highlights contract.
  if (changedFiles.has('CHANGELOG.md')) {
    const cl = readFile(cwd, 'CHANGELOG.md');
    if (cl !== null) {
      violations.push(...checkChangelogTopSection(cl));
    }
  }

  // 6. Desktop N4 UI added-line AST red lines (raw color, raw SVG, raw Shadow/Gradient/Animate).
  let currentFile = '';
  const reported = new Set();
  for (const line of String(patchText || '').split(/\r?\n/)) {
    if (line.startsWith('+++ b/')) {
      currentFile = line.slice(6).replace(/\\/g, '/').trim();
      continue;
    }
    if (!line.startsWith('+') || line.startsWith('+++')) continue;
    const text = line.slice(1).trim();
    if (!text || text.startsWith('//')) continue;

    const isDesktopN4 = (
      (currentFile.startsWith('cmd/deskpeer/ui_n4/') || currentFile.startsWith('internal/ui/desktop/'))
      && currentFile.endsWith('.go')
      && !currentFile.endsWith('_gen.go')
      && !currentFile.endsWith('_test.go')
    );
    if (!isDesktopN4) continue;

    if (
      !currentFile.startsWith('internal/ui/desktop/styles/')
      && /\bui\.(Hex|RGB|RGBA|Oklch)\s*\(/.test(text)
      && !reported.has(`${currentFile}:color`)
    ) {
      reported.add(`${currentFile}:color`);
      violations.push(
        `${currentFile} 在 styles 目录外新增了裸色值调用 (ui.Hex/RGB/RGBA/Oklch)，请改用 internal/ui/desktop/styles 令牌。`,
      );
    }

    if (
      !currentFile.startsWith('internal/ui/desktop/icons/')
      && /\bui\.(MustParseSVG|ParseSVG)\s*\(/.test(text)
      && !reported.has(`${currentFile}:svg`)
    ) {
      reported.add(`${currentFile}:svg`);
      violations.push(
        `${currentFile} 在 icons 目录外新增了裸 SVG 解析 (ui.ParseSVG/MustParseSVG)，请统一归口到 internal/ui/desktop/icons。`,
      );
    }

    if (
      currentFile.startsWith('cmd/deskpeer/ui_n4/')
      && /\.(Shadow|InsetShadow|LinearGradient|BorderLinearGradient|Animate|AnimateTo|Spring)\s*\(/.test(text)
      && !reported.has(`${currentFile}:rawstyle`)
    ) {
      reported.add(`${currentFile}:rawstyle`);
      violations.push(
        `${currentFile} 在 ui_n4 页面层新增了裸样式/动效调用 (.Shadow/.LinearGradient/.Animate/.Spring 等)，请走 styles/motion/kit 封装。`,
      );
    }
  }

  return violations;
}

export function evaluateStop(payload, { gitRunner = runGit, readFile = defaultReadFile } = {}) {
  if (payload?.continuationActive === true) return {};
  if (payload?.terminationReason && payload.terminationReason !== 'NO_TOOL_CALL') return {};

  const cwd = String(payload?.cwd || process.cwd()).trim();
  if (!cwd) return {};

  let numstatText = '';
  let patchText = '';
  try {
    numstatText = gitRunner(cwd, ['diff', '--numstat', 'HEAD']);
    if (!numstatText.trim()) return {};
    patchText = gitRunner(cwd, ['diff', '-U0', 'HEAD']);
  } catch {
    return {};
  }

  const violations = checkDiffViolations({ cwd, numstatText, patchText, readFile });
  if (violations.length === 0) return {};

  return {
    decision: 'continue',
    reason: `[DeskPeer Stop 门禁] 检测到以下规约违规，请先修复再结束本轮：\n- ${violations.join('\n- ')}`,
  };
}

function main() {
  try {
    const raw = fs.readFileSync(0, 'utf8').trim();
    const payload = raw ? JSON.parse(raw) : {};
    process.stdout.write(JSON.stringify(evaluateStop(payload)));
  } catch {
    process.stdout.write('{}');
  }
}

const isDirectRun = Boolean(
  process.argv[1]
  && pathToFileURL(path.resolve(process.argv[1])).href.toLowerCase() === import.meta.url.toLowerCase(),
);
if (isDirectRun) {
  main();
}
