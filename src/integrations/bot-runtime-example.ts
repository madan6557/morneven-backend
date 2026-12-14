import { open, readFile, rename, unlink } from 'node:fs/promises';
import { randomUUID } from 'node:crypto';
import { setTimeout } from 'node:timers/promises';
import { MornevenBotRuntime } from './bot-runtime.js';

const server = process.env.MORNEVEN_URL;
const tokenPath = process.env.MORNEVEN_BOT_TOKEN_FILE;
if (!server || !tokenPath) throw new Error('Set MORNEVEN_URL and MORNEVEN_BOT_TOKEN_FILE');

if (process.argv[2] === 'pair') {
  const chunks: Buffer[] = [];
  for await (const chunk of process.stdin) chunks.push(Buffer.from(chunk));
  const code = Buffer.concat(chunks).toString('utf8').trim();
  const staging = `${tokenPath}.${randomUUID()}.tmp`;
  const handle = await open(staging, 'wx', 0o600);
  try {
    const { botId, token } = await new MornevenBotRuntime(server).pair(code);
    await handle.writeFile(`${token}\n`);
    await handle.close();
    await rename(staging, tokenPath);
    console.log(`Paired runtime ${botId}`);
  } finally {
    await handle.close().catch(() => undefined);
    await unlink(staging).catch(() => undefined);
  }
} else {
  const runtime = new MornevenBotRuntime(server, (await readFile(tokenPath, 'utf8')).trim());
  const config = await runtime.config();
  console.log(`Ready for ${config.name}`);
  // Replace the reference response with the host runtime's normal agent invocation.
  for (;;) {
    const job = await runtime.claim();
    if (job) {
      const reply = `Pesan diterima: ${job.text.slice(0, 500)}`;
      await runtime.complete(job, reply);
    }
    await setTimeout(2500);
  }
}
