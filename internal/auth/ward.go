package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func wardSessionKey(jwtAccessSecret string) []byte {
	mac := hmac.New(sha256.New, []byte(jwtAccessSecret))
	mac.Write([]byte("morneven:ward-session"))
	return mac.Sum(nil)
}

func SignWardSession(jwtAccessSecret, userID, sessionID string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub": userID,
		"sid": sessionID,
		"aud": "ward",
		"iat": now.Unix(),
		"exp": now.Add(12 * time.Hour).Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(wardSessionKey(jwtAccessSecret))
}

func VerifyWardSession(jwtAccessSecret, token string) (userID, sessionID string, ok bool) {
	if token == "" {
		return "", "", false
	}
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) {
		if _, isHMAC := t.Method.(*jwt.SigningMethodHMAC); !isHMAC || t.Method.Alg() != "HS256" {
			return nil, fmt.Errorf("unexpected alg")
		}
		return wardSessionKey(jwtAccessSecret), nil
	}, jwt.WithAudience("ward"), jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return "", "", false
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return "", "", false
	}
	sub, _ := claims["sub"].(string)
	sid, _ := claims["sid"].(string)
	if sub == "" || sid == "" {
		return "", "", false
	}
	return sub, sid, true
}
