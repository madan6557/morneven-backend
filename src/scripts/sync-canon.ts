import { prisma } from '../config/prisma.js';
import { syncCanonContent } from '../modules/canon-sync/service.js';

async function main() {
  const result = await syncCanonContent({ actorUsername: 'author' });
  console.log('Canon sync complete', result);
}

main()
  .catch((error) => {
    console.error('Canon sync failed', error);
    process.exitCode = 1;
  })
  .finally(async () => {
    await prisma.$disconnect();
  });
