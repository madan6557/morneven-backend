import { getStorageCleanupReport } from '../utils/storage-cleanup.js';

try {
  const { orphanedObjects, orphanedBytes } = await getStorageCleanupReport();
  console.log(JSON.stringify({ orphanedObjects, orphanedBytes }));
  process.exit(0);
} catch {
  console.error('Storage candidate report unavailable');
  process.exit(1);
}
