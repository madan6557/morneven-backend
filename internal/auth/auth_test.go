package auth

import (
	"testing"
	"time"
)

func TestAccessAndRefreshTokens(t *testing.T) {
	secret := "super-secret-key-at-least-16-bytes"
	u := AuthUser{ID: "u-1", Username: "miky", Role: "author", Level: 7, Track: "executive", SessionID: "s-1"}

	tok, err := SignAccessToken(secret, u, time.Hour)
	if err != nil {
		t.Fatalf("sign access: %v", err)
	}
	got, err := ParseAccessToken(secret, tok)
	if err != nil {
		t.Fatalf("parse access: %v", err)
	}
	if got.ID != "u-1" || got.Username != "miky" || got.Level != 7 || got.SessionID != "s-1" {
		t.Fatalf("unexpected claims: %+v", got)
	}

	r1, err := SignRefreshToken(secret, "u-1", "s-1")
	if err != nil {
		t.Fatalf("sign refresh 1: %v", err)
	}
	r2, err := SignRefreshToken(secret, "u-1", "s-1")
	if err != nil {
		t.Fatalf("sign refresh 2: %v", err)
	}
	if r1 == r2 {
		t.Fatalf("refresh tokens issued in the same second must have unique jti")
	}
}

func TestWardSessionIsolation(t *testing.T) {
	secret := "ward-test-secret-at-least-16-bytes"
	accessTok, _ := SignAccessToken(secret, AuthUser{ID: "u-1", SessionID: "s-1"}, time.Hour)
	if _, _, ok := VerifyWardSession(secret, accessTok); ok {
		t.Fatalf("access token must not verify as ward session token")
	}

	wardTok, err := SignWardSession(secret, "u-1", "s-1")
	if err != nil {
		t.Fatalf("sign ward: %v", err)
	}
	uid, sid, ok := VerifyWardSession(secret, wardTok)
	if !ok || uid != "u-1" || sid != "s-1" {
		t.Fatalf("unexpected ward verification: ok=%v uid=%s sid=%s", ok, uid, sid)
	}
}

func TestRoleAndClearanceRules(t *testing.T) {
	if NormalizeUserRole("personel", 7) != "admin" {
		t.Fatalf("level 7 personel should normalize to admin")
	}
	if NormalizeUserRole("author", 7) != "author" {
		t.Fatalf("author must stay author")
	}
	if !CanWriteLore(&AuthUser{Level: 6, Track: "field"}, "creatures") {
		t.Fatalf("L6 field should write creatures")
	}
	if CanWriteLore(&AuthUser{Level: 6, Track: "field"}, "technology") {
		t.Fatalf("L6 field must not write technology")
	}
	if !CanWriteProjects(&AuthUser{Level: 6, Track: "mechanic"}) {
		t.Fatalf("L6 mechanic should write projects")
	}
}
