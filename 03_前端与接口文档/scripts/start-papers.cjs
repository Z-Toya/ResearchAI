const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { execFileSync, spawn } = require('node:child_process');

const root = path.resolve(__dirname, '..');
const runtime = path.join(root, '.runtime', 'papers-ui');
const envFile = path.join(runtime, 'service-env.json');
const pidFile = path.join(runtime, 'pids.json');
const go = path.join(root, '.runtime', 'tools', 'go', 'bin', 'go.exe');
const python = path.join(root, '.runtime', 'rag-venv', 'Scripts', 'python.exe');
const npm = path.join(root, '.runtime', 'tools', 'npm', 'package', 'bin', 'npm-cli.js');
const url = 'http://127.0.0.1:8080/login';
fs.mkdirSync(runtime, { recursive: true });
if (!fs.existsSync(envFile)) {
  const data = path.join(runtime, 'data');
  const config = { APP_PROFILE: 'demo', SEED_DEMO: 'true', DEMO_QUICK_SWITCH: 'true', LLM_MODE: 'mock', DB_DRIVER: 'sqlite', SQLITE_PATH: path.join(data, 'research_ai.db'), UPLOAD_DIR: path.join(data, 'uploads'), INDEX_DIR: path.join(data, 'indexes'), EMBEDDING_DIR: path.join(data, 'indexes', 'models'), JWT_SECRET: crypto.randomBytes(32).toString('hex'), RAG_SERVICE_TOKEN: crypto.randomBytes(32).toString('hex'), RAG_BASE_URL: 'http://127.0.0.1:8001', BIND_ADDR: '127.0.0.1', PORT: '8080', CONFIG_PATH: path.join(root, 'backend-go', 'config.yaml'), FRONTEND_DIST: path.join(root, 'frontend', 'dist'), ANONYMIZED_TELEMETRY: 'False', PYTHONUTF8: '1', NO_PROXY: 'localhost,127.0.0.1' };
  fs.writeFileSync(envFile, JSON.stringify(config, null, 2));
}
const config = JSON.parse(fs.readFileSync(envFile, 'utf8'));
const env = { ...process.env, ...config, CGO_ENABLED: '0', GOTOOLCHAIN: 'local', GOPATH: path.join(root, 'backend-go', '.runtime', 'gopath'), GOCACHE: path.join(root, 'backend-go', '.runtime', 'gocache'), PATH: path.dirname(process.execPath) + path.delimiter + process.env.PATH };
for (const dir of [config.UPLOAD_DIR, config.INDEX_DIR]) fs.mkdirSync(dir, { recursive: true });
let pids = fs.existsSync(pidFile) ? JSON.parse(fs.readFileSync(pidFile, 'utf8').replace(/^\uFEFF/, '')) : {};
function alive(pid) { if (!pid) return false; try { process.kill(pid, 0); return true; } catch { return false; } }
function background(name, file, args, cwd) {
  const out = fs.openSync(path.join(runtime, name + '.stdout.log'), 'a');
  const err = fs.openSync(path.join(runtime, name + '.stderr.log'), 'a');
  const child = spawn(file, args, { cwd, env, detached: true, windowsHide: true, stdio: ['ignore', out, err] });
  fs.closeSync(out); fs.closeSync(err);
  child.unref(); pids[name] = child.pid;
  fs.writeFileSync(pidFile, JSON.stringify(pids));
}
async function healthy(endpoint) { try { return (await fetch(endpoint, { signal: AbortSignal.timeout(2000) })).ok; } catch { return false; } }
async function waitFor(endpoint, seconds) {
  for (let i = 0; i < seconds; i++) { if (await healthy(endpoint)) return; await new Promise((done) => setTimeout(done, 1000)); }
  throw new Error('Service did not become ready: ' + endpoint + '. Check logs in ' + runtime);
}
async function main() {
  for (const file of [go, python, npm]) if (!fs.existsSync(file)) throw new Error('Missing local development tool: ' + file);
  if (!await healthy('http://127.0.0.1:8001/health') && !alive(pids.rag)) {
    console.log('Starting PDF parsing and retrieval service...');
    background('rag', python, ['-m', 'uvicorn', 'app.main:app', '--host', '127.0.0.1', '--port', '8001'], path.join(root, 'rag-python'));
  }
  if (!process.argv.includes('--skip-build')) {
    console.log('Building the frontend with real API connections...');
    execFileSync(process.execPath, [npm, 'run', 'build:integration'], { cwd: path.join(root, 'frontend'), env, stdio: 'inherit', windowsHide: true });
  }
  if (!await healthy('http://127.0.0.1:8080/readyz')) {
    if (alive(pids.backend)) throw new Error('The previous backend is still starting. Please check its log and retry.');
    console.log('Building and starting the backend...');
    for (const command of ['server', 'migrate']) execFileSync(go, ['-C', path.join(root, 'backend-go'), 'build', '-mod=readonly', '-o', path.join(runtime, command + '.exe'), './cmd/' + command], { cwd: root, env, stdio: 'inherit', windowsHide: true });
    execFileSync(path.join(runtime, 'migrate.exe'), ['-seed'], { cwd: path.join(root, 'backend-go'), env, stdio: 'inherit', windowsHide: true });
    background('backend', path.join(runtime, 'server.exe'), [], path.join(root, 'backend-go'));
  }
  console.log('Waiting for local services (the first run downloads an embedding model)...');
  await waitFor('http://127.0.0.1:8080/readyz', 60);
  await waitFor('http://127.0.0.1:8001/health', 240);
  console.log('Ready: ' + url);
  console.log('Use the student demo entry on the login page. Uploads, parsing and retrieval use real local services.');
  if (!process.argv.includes('--no-open')) spawn('rundll32.exe', ['url.dll,FileProtocolHandler', url], { detached: true, windowsHide: true, stdio: 'ignore' }).unref();
}
main().catch((error) => { console.error(error.message); process.exitCode = 1; });
