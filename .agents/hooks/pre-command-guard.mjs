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
    if (/(^|\s)rm\s+-[^\s]*r[^\s]*f[^\s]*\s+\/(\s|$)/i.test(seg)) {
      return {
        decision: 'deny',
        reason: '拦截高危根目录递归删除命令。',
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
