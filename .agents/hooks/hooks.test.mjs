import assert from 'node:assert/strict';
import test from 'node:test';

import { evaluatePreCommand } from './pre-command-guard.mjs';
import { evaluatePreEdit } from './pre-edit-guard.mjs';
import { checkDiffViolations, evaluateStop } from './stop-quality-gate.mjs';

test('pre-edit-guard blocks generated UI tokens, locales catalog, and secret files', () => {
  const blocked = [
    'D:\\Work\\CodeRepos\\deskpeer\\internal\\ui\\desktop\\styles\\tokens_gen.go',
    'android/app/src/main/java/top/syngnat/deskpeer/ui/n4/styles/N4TokensGen.kt',
    'ios/DeskPeerApp/UI/N4/Motion/N4MotionTokensGen.swift',
    'internal/locales/catalog_gen.go',
    'internal/updatecache/mirror_base_build.go',
    '.env',
    '.env.production',
    'android/keystore.properties',
    'certs/release.p12',
    'data/deskpeer.db',
  ];
  for (const p of blocked) {
    const res = evaluatePreEdit({ toolCall: { args: { Path: p } } });
    assert.equal(res.decision, 'deny', `expected deny for ${p}`);
  }

  const allowed = [
    'ui-spec/styles/n4-tokens.json',
    'cmd/deskpeer/ui_n4/devices/page.go',
    '.env.example',
    'internal/auth/testdata/sample.pem',
    'internal/locales/zh-Hans.json',
  ];
  for (const p of allowed) {
    const res = evaluatePreEdit({ toolCall: { args: { Path: p } } });
    assert.deepEqual(res, {}, `expected allow for ${p}`);
  }
});

test('pre-command-guard blocks root recursive delete and allows git/gh/quoted commands', () => {
  assert.equal(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'rm -rf /' } } }).decision,
    'deny',
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'git commit -m "feat: update" && git push origin feat/x' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'git push --force origin main' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'SKIP_LOCAL_VERIFY=1 git push' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'git tag android-v0.1.58' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'git reset --hard HEAD~1' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'gh workflow run release.yml --repo Syngnat/deskpeer' } } }),
    {},
  );
  // Quoted text mentioning rm -rf / must not false-positive.
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'git commit -m "docs: warn against rm -rf /"' } } }),
    {},
  );
  assert.deepEqual(
    evaluatePreCommand({ toolCall: { args: { CommandLine: 'go test -count=1 ./internal/repoguard' } } }),
    {},
  );
});

test('stop-quality-gate flags ui-spec drift, N4 line/AST violations, CRLF loss, and version drift', () => {
  const files = new Map([
    ['cmd/deskpeer/home_view.go', 'x\n'.repeat(625)],
    ['cmd/deskpeer/ui_n4/devices/page.go', 'x\n'.repeat(405)],
    ['tools/build-ffmpeg-minimal.ps1', 'Write-Host "no crlf"\n'],
    ['mygo.json', JSON.stringify({ version: '0.1.58' })],
    ['android/app/build.gradle.kts', 'versionName = "0.1.57"\nversionCode = 58'],
    ['internal/server/server.go', 'const Version = "0.1.58"'],
    ['internal/buildinfo/version.go', 'const Version = "0.1.57"'],
    ['ios/project.yml', 'MARKETING_VERSION: "0.1.58"\nCURRENT_PROJECT_VERSION: "57"'],
    ['CHANGELOG.md', '## 0.1.58\n\n### 中文\n\n- 修复 `internal/capture/dxgi.go` 问题。\n'],
  ]);
  const readFile = (_cwd, rel) => (files.has(rel) ? files.get(rel) : null);

  const numstatText = [
    '5\t2\tui-spec/styles/n4-tokens.json',
    '10\t0\tcmd/deskpeer/home_view.go',
    '20\t0\tcmd/deskpeer/ui_n4/devices/page.go',
    '1\t1\ttools/build-ffmpeg-minimal.ps1',
    '1\t1\tmygo.json',
    '3\t0\tCHANGELOG.md',
  ].join('\n');

  const patchText = [
    '+++ b/cmd/deskpeer/ui_n4/devices/page.go',
    '+c := ui.Hex("#112233")',
    '+box.Shadow(4)',
    '+// ui.Hex("#000000") inside comment should be ignored',
  ].join('\n');

  const violations = checkDiffViolations({ cwd: '/repo', numstatText, patchText, readFile });
  assert.ok(violations.some((v) => v.includes('ui-spec/*.json')));
  assert.ok(violations.some((v) => v.includes('cmd/deskpeer/home_view.go')));
  assert.ok(violations.some((v) => v.includes('cmd/deskpeer/ui_n4/devices/page.go') && v.includes('400')));
  assert.ok(violations.some((v) => v.includes('ui.Hex')));
  assert.ok(violations.some((v) => v.includes('.Shadow')));
  assert.ok(violations.some((v) => v.includes('CRLF')));
  assert.ok(violations.some((v) => v.includes('android/app/build.gradle.kts')));
  assert.ok(violations.some((v) => v.includes('internal/buildinfo/version.go')));
  assert.ok(violations.some((v) => v.includes('CURRENT_PROJECT_VERSION')));
  assert.ok(violations.some((v) => v.includes('CHANGELOG.md')));
});

test('stop-quality-gate passes clean changes and skips when continuationActive=true', () => {
  const files = new Map([
    ['CHANGELOG.md', '## 0.1.58\n\n### 中文\n\n- 修复：优化远控会话断线重连提示。\n\n#### 技术细节\n\n- 调整 `internal/session/engine.go`。\n'],
    ['cmd/deskpeer/ui_n4/devices/page.go', 'package devices\n'.repeat(120)],
  ]);
  const readFile = (_cwd, rel) => (files.has(rel) ? files.get(rel) : null);

  const violations = checkDiffViolations({
    cwd: '/repo',
    numstatText: '4\t0\tCHANGELOG.md\n5\t2\tcmd/deskpeer/ui_n4/devices/page.go',
    patchText: '+++ b/cmd/deskpeer/ui_n4/devices/page.go\n+kit.Card(styles.SurfaceCard)',
    readFile,
  });
  assert.deepEqual(violations, []);

  // Must not loop when continuationActive is true.
  const skipped = evaluateStop(
    { continuationActive: true, terminationReason: 'NO_TOOL_CALL', cwd: '/repo' },
    { gitRunner: () => { throw new Error('should not invoke git'); } },
  );
  assert.deepEqual(skipped, {});
});
