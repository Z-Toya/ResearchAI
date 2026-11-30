package jwt

import (
	"github.com/golang-jwt/jwt/v5"
	"time"
)

const issuer = "researchai"

func Issue(id, secret string) (string, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{Subject: id, Issuer: issuer, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(2 * time.Hour))}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}
func Verify(raw, secret string) (string, error) {
	claims := new(jwt.RegisteredClaims)
	_, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) { return []byte(secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired())
	return claims.Subject, err
}
