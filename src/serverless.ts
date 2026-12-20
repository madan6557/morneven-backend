// Quiescence agreement for the host-owned core wake controller.
// A failed or expired agreement resumes scheduling automatically.
let activities = 0;
let drainedUntil = 0;
let lastActivity = Date.now();
export const serverlessEnabled = process.env.MORNEVEN_SERVERLESS === '1';
export const isSleepPrepared = () => serverlessEnabled && Date.now() < drainedUntil;
export const activitySnapshot = () => ({ activities, lastActivity });
export const beginActivity = () => {
  activities += 1;
  lastActivity = Date.now();
  let finished = false;
  return () => {
    if (finished) return;
    finished = true;
    activities -= 1;
    lastActivity = Date.now();
  };
};
export const runBackgroundActivity = <T>(task: () => Promise<T>): Promise<T> => {
  const finish = beginActivity();
  return Promise.resolve().then(task).finally(finish);
};
export const prepareSleep = () => {
  if (!serverlessEnabled || activities !== 0 || isSleepPrepared()) return false;
  drainedUntil = Date.now() + 30_000;
  return true;
};
export const releaseSleep = () => { drainedUntil = 0; };
