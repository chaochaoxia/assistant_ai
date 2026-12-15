package auth

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
)

// GenerateSalt 生成 16 字节随机盐值（32 位十六进制字符串）。
func GenerateSalt() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate salt failed: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// HashPassword 使用加盐 MD5（md5(password + salt)）计算密码摘要。
func HashPassword(password, salt string) string {
	sum := md5.Sum([]byte(password + salt))
	return hex.EncodeToString(sum[:])
}

// VerifyPassword 使用常量时间比较校验密码与存储的加盐 MD5 摘要是否一致。
func VerifyPassword(password, salt, expectedHash string) bool {
	actual := HashPassword(password, salt)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expectedHash)) == 1
}
