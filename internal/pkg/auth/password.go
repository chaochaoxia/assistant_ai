package auth

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
)

// HashPassword 使用纯 MD5（不加盐）计算密码摘要。
func HashPassword(password string) string {
	sum := md5.Sum([]byte(password))
	return hex.EncodeToString(sum[:])
}

// VerifyPassword 使用常量时间比较校验密码与存储的 MD5 摘要是否一致。
func VerifyPassword(password, expectedHash string) bool {
	actual := HashPassword(password)
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expectedHash)) == 1
}
