import { resetDatabasePool } from '../config/prisma.js';
import { Prisma } from '@prisma/client';

const connectionCodes = new Set(['P1001', 'P1002', 'P1008', 'P1017', 'P2024', 'P2037']);

/**
 * True when the database could not answer, so the request may work later.
 * Also replaces the connection pool when the server has closed it.
 */
export const isDatabaseUnavailable = (error: unknown) => {
  if (error instanceof Prisma.PrismaClientKnownRequestError) {
    if (error.code === 'P1017') void resetDatabasePool();
    return connectionCodes.has(error.code);
  }
  return error instanceof Prisma.PrismaClientInitializationError || error instanceof Prisma.PrismaClientRustPanicError;
};
