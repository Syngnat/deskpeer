import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

export function evaluatePreEdit(payload) {
  const args = payload?.toolCall?.args || {};
  const rawPath = String(args.Path || args.path || args.TargetFile || '').trim();
  if (!rawPath) return {};
  const normalized = rawPath.replace(/\\/g, '/');
  const lower = normalized.toLowerCase();

  // Block hand-editing generated UI token files and MyGo locale catalogs.
  if (/(^|\/)internal\/ui\/desktop\/.+_gen\.go$/.test(lower)) {
    return {
      decision: 'deny',
      reason: '禁止手改 UI 令牌生成文件 (*_gen.go)；请修改 ui-spec/ 后运行 go run ./tools/gen-ui-spec。',
    };
  }
  if (/(^|\/)android\/.+gen\.kt$/.test(lower) || /(^|\/)ios\/.+gen\.swift$/.test(lower)) {
    return {
      decision: 'deny',
      reason: '禁止手改移动端 UI 令牌生成文件 (*Gen.kt / *Gen.swift)；请修改 ui-spec/ 后运行 go run ./tools/gen-ui-spec -target all。',
    };
  }
  if (/(^|\/)internal\/locales\/catalog_gen\.go$/.test(lower)) {
    return {
      decision: 'deny',
      reason: '禁止手改 internal/locales/catalog_gen.go；请修改语言 JSON 后走 mygo generate。',
    };
  }
  if (/(^|\/)internal\/updatecache\/mirror_base_build\.go$/.test(lower)) {
    return {
      decision: 'deny',
      reason: '禁止手改构建期生成物 internal/updatecache/mirror_base_build.go（由 deskpeer-buildprep 生成）。',
    };
  }

  // Block writing secret/keystore/credential/database files into the repository (except testdata/).
  if (!/(^|\/)testdata(\/|$)/.test(lower)) {
    const base = path.posix.basename(lower);
    const isEnvSecret = (base === '.env' || base.startsWith('.env.')) && base !== '.env.example';
    const isKeystoreProp = /(^|\/)android\/keystore\.properties$/.test(lower);
    const isSecretExt = /\.(jks|keystore|p12|pfx|pem|key|db|db-shm|db-wal)$/.test(base);
    if (isEnvSecret || isKeystoreProp || isSecretExt) {
      return {
        decision: 'deny',
        reason: `禁止向仓库写入凭据/密钥/签名证书或本地数据库文件 (${path.posix.basename(normalized)})。`,
      };
    }
  }

  return {};
}

function main() {
  try {
    const raw = fs.readFileSync(0, 'utf8').trim();
    const payload = raw ? JSON.parse(raw) : {};
    process.stdout.write(JSON.stringify(evaluatePreEdit(payload)));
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
