import { Prisma } from '@prisma/client';

const connectionCodes = new Set(['P1001', 'P1002', 'P1008', 'P1017', 'P2024', 'P2037']);

/** True when the database could not answer, so the request may work later. */
export const isDatabaseUnavailable = (error: unknown) => {
  if (error instanceof Prisma.PrismaClientKnownRequestError) return connectionCodes.has(error.code);
  return error instanceof Prisma.PrismaClientInitializationError || error instanceof Prisma.PrismaClientRustPanicError;
};
