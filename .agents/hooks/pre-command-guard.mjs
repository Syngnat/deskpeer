import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

// Strip quoted literals so commit messages or grep patterns do not trigger false positives.
export function stripQuotedSegments(commandLine) {
  let out = '';
  let quote = null;
  for (let i = 0; i < commandLine.length; i++) {
    const ch = commandLine[i];
    if (quote) {
      if (ch === '\\' && quote === '"' && i + 1 < commandLine.length) {
        i++;
        continue;
      }
      if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      out += ' ';
      continue;
    }
    out += ch;
  }
  return out;
}

export function evaluatePreCommand(payload) {
  const args = payload?.toolCall?.args || {};
  const rawCmd = String(args.CommandLine || args.commandLine || args.command || '').trim();
  if (!rawCmd) return {};

  const unquoted = stripQuotedSegments(rawCmd);
  const segments = unquoted
    .split(/(?:&&|\|\||;|\r?\n)+/)
    .map((s) => s.trim())
    .filter(Boolean);

  for (const seg of segments) {
    if (/(^|\s)git\s+push\b[^\n]*(--force|-f)\b[^\n]*\b(main|master)\b/i.test(seg)) {
      return {
        decision: 'deny',
        reason: '禁止对 main/master 分支执行 force push。',
      };
    }
    if (/(^|\s)rm\s+-[^\s]*r[^\s]*f[^\s]*\s+\/(\s|$)/i.test(seg)) {
      return {
        decision: 'deny',
        reason: '拦截高危根目录递归删除命令。',
      };
    }
    if (/(^|\s)git\s+tag\b[^\n]*\b(android-v|server-v|ios-v)[0-9]/i.test(seg)) {
      return {
        decision: 'deny',
        reason: 'DeskPeer 全端共用统一 v<version> 标签契约，禁止创建分平台标签 (android-v*/server-v*/ios-v*)。',
      };
    }
    if (/(^|\s)SKIP_LOCAL_VERIFY=1\b/i.test(seg)) {
      return {
        decision: 'force_ask',
        reason: '检测到 SKIP_LOCAL_VERIFY=1（将跳过 .githooks/pre-push 本地预检），需人工确认后再执行。',
      };
    }
    if (/(^|\s)gh\s+workflow\s+run\b[^\n]*(release|android-release|ios-release)\.yml\b/i.test(seg)) {
      return {
        decision: 'force_ask',
        reason: '涉及触发正式发布工作流（需先确认目标提交 CI Gate 全绿且版本已同步），需人工确认后再执行。',
      };
    }
    if (/(^|\s)gh\s+release\s+(create|delete|edit|upload)\b/i.test(seg)) {
      return {
        decision: 'force_ask',
        reason: '涉及 GitHub Release 变更，需人工确认后再执行。',
      };
    }
    if (/(^|\s)git\s+push\b/i.test(seg)) {
      return {
        decision: 'force_ask',
        reason: '涉及远端推送（git push），需人工确认后再执行。',
      };
    }
    if (/(^|\s)git\s+reset\s+--hard\b/i.test(seg)) {
      return {
        decision: 'force_ask',
        reason: '涉及 git reset --hard（可能丢失未提交修改），需人工确认。',
      };
    }
  }
  return {};
}

function main() {
  try {
    const raw = fs.readFileSync(0, 'utf8').trim();
    const payload = raw ? JSON.parse(raw) : {};
    process.stdout.write(JSON.stringify(evaluatePreCommand(payload)));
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
