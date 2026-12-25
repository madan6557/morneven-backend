// Fails when the image's fetch() skips HTTPS_PROXY, the only way out of a HIVE container.
import { spawn } from 'node:child_process';
import { createServer } from 'node:http';

const image = process.argv[2];
if (!image) throw new Error('Usage: node scripts/check-image-egress.mjs <image>');

const target = 'challenges.cloudflare.com:443';
let seen = '';
const proxy = createServer();
proxy.on('connect', (req, socket) => {
  seen = req.url ?? '';
  socket.end('HTTP/1.1 502 Bad Gateway\r\n\r\n');
});
await new Promise((resolve) => proxy.listen(0, '127.0.0.1', resolve));

const url = `http://127.0.0.1:${proxy.address().port}`;
const request = `fetch('https://${target}/', { signal: AbortSignal.timeout(8000) }).catch(() => {})`;
await new Promise((resolve, reject) => {
  const args = ['run', '--rm', '--network', 'host', '-e', `HTTPS_PROXY=${url}`, image, 'node', '-e', request];
  spawn('docker', args, { stdio: 'inherit' }).on('error', reject).on('exit', resolve);
});
proxy.close();

if (seen !== target) {
  console.error(`The image did not use HTTPS_PROXY (proxy saw: ${seen || 'nothing'})`);
  process.exit(1);
}
console.log(`The image reached ${seen} through HTTPS_PROXY`);
