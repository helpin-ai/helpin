import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, cp, mkdir, writeFile, readFile, stat, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';
import { waitForAPI } from './readiness.mjs';
const root = new URL('../', import.meta.url);

test('public readiness waits for the expected installation and configuration', async t => {
  const states = [new Response('', { status: 401 }),
    Response.json({ public_widget_url: 'http://test', app_email_configured: false }),
    Response.json({ public_widget_url: 'http://test', app_email_configured: true })];
  t.mock.method(globalThis, 'fetch', async () => states.shift());
  assert.equal((await waitForAPI('http://test', true, 2000)).app_email_configured, true);
});

test('public readiness fails closed on another installation', async t => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ public_widget_url: 'http://other', app_email_configured: true }));
  await assert.rejects(waitForAPI('http://test', true, 0), /expected configuration/);
});

test('install generates independent stable secrets and never executes dotenv contents', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'community-installer-'));
  try {
    for (const file of ['setup.sh', '.env.example', 'apps.example.json']) await cp(new URL(file, root), join(dir, file));
    await mkdir(join(dir, 'bin'));
    await writeFile(join(dir, 'bin/docker'), '#!/bin/sh\nexit 0\n', { mode: 0o755 });
    const run = command => execFileSync('bash', [join(dir, 'setup.sh'), command], { env: { ...process.env, PATH: `${dir}/bin:${process.env.PATH}` }, stdio: 'pipe' });
    run('install');
    const generated = await readFile(join(dir, '.env'), 'utf8');
    const values = Object.fromEntries(generated.split('\n').filter(line => /^[A-Z0-9_]+=/.test(line)).map(line => [line.slice(0, line.indexOf('=')), line.slice(line.indexOf('=') + 1)]));
    const keys = ['POSTGRES_PASSWORD', 'HELPIN_DB_PASSWORD', 'RUNTIME_DB_PASSWORD', 'TEMPORAL_DB_PASSWORD', 'VISIBILITY_DB_PASSWORD', 'GARAGE_SECRET_KEY', 'GARAGE_RPC_SECRET', 'JWT_SECRET', 'WIDGET_SECRET_ENCRYPTION_KEY', 'WIDGET_OTP_SECRET', 'WEBHOOK_ENCRYPTION_KEY', 'TOTP_ENCRYPTION_KEY', 'EVENTS_INTERNAL_API_SECRET', 'INTERNAL_API_SECRET', 'AI_CONNECTION_ENCRYPTION_KEY', 'AGENT_RUNTIME_MODEL_CREDENTIAL_ENCRYPTION_KEY', 'AGENT_RUNTIME_MCP_CREDENTIAL_ENCRYPTION_KEY', 'CRM_ENCRYPTION_KEY', 'GIT_OAUTH_ENCRYPTION_KEY', 'EXTERNAL_A2A_ENCRYPTION_KEY'];
    assert.equal(new Set(keys.map(key => values[key])).size, keys.length);
    for (const key of keys) assert.ok(values[key].length >= 43, `${key} not initialized`);
    assert.match(values.GARAGE_ACCESS_KEY, /^GK[0-9a-f]{32}$/);
    assert.equal((await stat(join(dir, '.env'))).mode & 0o777, 0o600);
    const malicious = generated + `\nUNUSED=$(touch ${dir}/executed)\n`;
    await writeFile(join(dir, '.env'), malicious);
    run('install'); run('start');
    assert.equal(await readFile(join(dir, '.env'), 'utf8'), malicious);
    await assert.rejects(stat(join(dir, 'executed')), { code: 'ENOENT' });
  } finally { await rm(dir, { recursive: true, force: true }); }
});

test('settings written by helpin install/configure reach the API and worker', async () => {
  const example = await readFile(new URL('.env.example', root), 'utf8');
  const compose = await readFile(new URL('compose.yaml', root), 'utf8');
  for (const key of ['SMTP_HOST', 'SMTP_PORT', 'SMTP_USERNAME', 'SMTP_PASSWORD', 'SMTP_FROM', 'SMTP_TLS_MODE',
    'OPENROUTER_API_KEY', 'OPENAI_API_KEY', 'ANTHROPIC_API_KEY', 'INTERNAL_API_SECRET',
    'CRM_MEETING_CAPTURE_PROVIDER', 'RECALL_BASE_URL', 'RECALL_API_KEY', 'RECALL_WEBHOOK_SECRET',
    'VEXA_BASE_URL', 'VEXA_API_KEY', 'VEXA_WEBHOOK_SECRET',
    'GMAIL_CLIENT_ID', 'GMAIL_CLIENT_SECRET', 'GMAIL_OAUTH_REDIRECT_URL']) {
    assert.match(example, new RegExp(`^${key}=`, 'm'), `${key} missing from .env.example`);
    assert.match(compose, new RegExp(`\\$\\{${key}[:}]`), `${key} not passed by compose.yaml`);
  }
});

test('bundle launch and event contracts agree with the Runtime template', async () => {
  const compose = await readFile(new URL('compose.yaml', root), 'utf8');
  const app = JSON.parse(await readFile(new URL('apps.example.json', root), 'utf8')).apps[0];
  assert.match(compose, /AGENT_RUNTIME_LAUNCH_ENABLED: 'true'/);
  assert.match(compose, new RegExp(`AGENT_RUNTIME_EVENT_PROTOCOL: ${app.event_protocol}`));
  assert.equal(app.require_run_model_credentials, true);
  assert.equal(app.browser.enabled, false);
  assert.equal(app.model_credential_callback.token_env, 'HELPIN_INTERNAL_API_SECRET');
  const fixture = JSON.parse(await readFile(new URL('tests/apps.fixture.json', root), 'utf8')).apps[0];
  fixture.model_endpoints = [];
  assert.deepEqual(fixture, app);
});
