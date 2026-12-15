package auth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidToken = errors.New("invalid or expired token")
)

// Claims 定义 JWT 载荷，携带用于多用户隔离的 user_id 与 RBAC 角色 role。
type Claims struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

// JWTManager 负责签发与校验用户 JWT Token。
type JWTManager struct {
	secret []byte
	expire time.Duration
}

// NewJWTManager 创建 JWT 管理器。
func NewJWTManager(secret string, expire time.Duration) (*JWTManager, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, fmt.Errorf("jwt secret is required")
	}
	if expire <= 0 {
		expire = 7 * 24 * time.Hour
	}
	return &JWTManager{
		secret: []byte(secret),
		expire: expire,
	}, nil
}

// GenerateToken 为指定用户签发 HS256 JWT，并返回过期时间（role 留空时默认 "user"）。
func (m *JWTManager) GenerateToken(userID, username string, role ...string) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(m.expire)

	userRole := "user"
	if len(role) > 0 && strings.TrimSpace(role[0]) != "" {
		userRole = strings.TrimSpace(role[0])
	}

	claims := Claims{
		UserID:   userID,
		Username: username,
		Role:     userRole,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign jwt failed: %w", err)
	}
	return signed, expiresAt, nil
}

// ParseToken 校验并解析 JWT Token。
func (m *JWTManager) ParseToken(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid || strings.TrimSpace(claims.UserID) == "" {
		return nil, ErrInvalidToken
	}
	if strings.TrimSpace(claims.Role) == "" {
		claims.Role = "user"
	}
	return claims, nil
}
