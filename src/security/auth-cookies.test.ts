import assert from 'node:assert/strict';
import { test } from 'node:test';

process.env.DATABASE_URL = 'postgresql://fixture:fixture@localhost:5432/fixture';
process.env.JWT_ACCESS_SECRET = 'fixture-access-secret';
process.env.JWT_REFRESH_SECRET = 'fixture-refresh-secret';
process.env.NODE_ENV = 'production';
process.env.AUTH_COOKIE_ENABLED = 'true';
process.env.AUTH_COOKIE_DOMAIN = '.example.test';

const { readUniqueCookie, trustedCookieOrigin, setAuthCookies } = await import('./auth-cookies.js');

test('rejects ambiguous, malformed and legacy session cookies', () => {
  const name = '__Host-morneven_access_token';
  assert.equal(readUniqueCookie(`${name}=valid`, name), 'valid');
  assert.equal(readUniqueCookie(`${name}=one; ${name}=two`, name), undefined);
  assert.equal(readUniqueCookie(`${name}=%ZZ`, name), undefined);
  assert.equal(readUniqueCookie('morneven_access_token=legacy', name), undefined);
});

test('unsafe cookie requests require an exact trusted Origin', () => {
  const allowed = ['https://www.example.test'];
  assert.equal(trustedCookieOrigin('POST', 'https://www.example.test', allowed), true);
  assert.equal(trustedCookieOrigin('POST', 'https://affiliate.example.test', allowed), false);
  assert.equal(trustedCookieOrigin('PATCH', undefined, allowed), false);
  assert.equal(trustedCookieOrigin('GET', undefined, allowed), true);
});

test('new production cookies are Secure, HttpOnly and host scoped', () => {
  const issued: Array<{name:string;options:Record<string,unknown>}> = [];
  const res = { clearCookie() {}, cookie(name:string,_value:string,options:Record<string,unknown>){issued.push({name,options});} };
  setAuthCookies(res as never,{token:'fixture-access',refreshToken:'fixture-refresh'});
  assert.equal(issued.length,2);
  for (const {name,options} of issued) {
    assert.ok(name.startsWith('__Host-'));
    assert.equal(options.secure,true);
    assert.equal(options.httpOnly,true);
    assert.equal(options.path,'/');
    assert.equal(options.domain,undefined);
  }
});
