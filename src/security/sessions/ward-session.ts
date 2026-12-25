import { createHmac } from 'node:crypto';
import jwt from 'jsonwebtoken';
import { env } from '../../config/env.js';

// A separate key keeps these tokens useless everywhere an access token is
// accepted, and access tokens useless here.
const key = createHmac('sha256', env.jwtAccessSecret).update('morneven:ward-session').digest();

export const signWardSession = (userId: string, sessionId: string) =>
  jwt.sign({ sid: sessionId }, key, { algorithm: 'HS256', subject: userId, audience: 'ward', expiresIn: '12h' });

export const verifyWardSession = (token?: string) => {
  if (!token) return null;
  try {
    const { sub, sid } = jwt.verify(token, key, { algorithms: ['HS256'], audience: 'ward' }) as jwt.JwtPayload;
    return sub && typeof sid === 'string' ? { userId: sub, sessionId: sid } : null;
  } catch {
    return null;
  }
};
