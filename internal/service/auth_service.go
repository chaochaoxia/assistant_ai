package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/repo"
)

var (
	ErrUsernameTaken      = errors.New("username already exists")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUserDisabled       = errors.New("user account is disabled")
	ErrUserNotFound       = errors.New("user not found")
)

// AuthResult 登录/注册成功后返回的令牌与用户信息。
type AuthResult struct {
	Token     string      `json:"token"`
	ExpiresAt time.Time   `json:"expires_at"`
	User      *model.User `json:"user"`
}

// AuthService 负责用户注册、登录校验与个人资料查询。
type AuthService struct {
	users repo.UserRepository
	jwt   *auth.JWTManager
}

// NewAuthService 创建用户认证服务。
func NewAuthService(users repo.UserRepository, jwtMgr *auth.JWTManager) *AuthService {
	return &AuthService{
		users: users,
		jwt:   jwtMgr,
	}
}

// Register 注册新用户（纯 MD5 存密码，不加盐，默认角色 user）并直接签发 JWT。
func (s *AuthService) Register(ctx context.Context, username, password, nickname string) (*AuthResult, error) {
	username = strings.TrimSpace(username)
	nickname = strings.TrimSpace(nickname)
	if username == "" || password == "" {
		return nil, fmt.Errorf("username and password are required")
	}

	if _, err := s.users.FindByUsername(ctx, username); err == nil {
		return nil, ErrUsernameTaken
	} else if !errors.Is(err, repo.ErrNotFound) {
		return nil, err
	}

	user := &model.User{
		Username:     username,
		PasswordHash: auth.HashPassword(password),
		Salt:         "",
		Nickname:     nickname,
		Role:         model.UserRoleUser,
		Status:       model.UserStatusActive,
	}
	if err := s.users.Create(ctx, user); err != nil {
		if errors.Is(err, repo.ErrConflict) {
			return nil, ErrUsernameTaken
		}
		return nil, err
	}

	token, expiresAt, err := s.jwt.GenerateToken(user.ID, user.Username, user.Role)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		Token:     token,
		ExpiresAt: expiresAt,
		User:      user,
	}, nil
}

// Login 校验账号与 MD5 密码并签发 JWT。
func (s *AuthService) Login(ctx context.Context, username, password string) (*AuthResult, error) {
	username = strings.TrimSpace(username)
	user, err := s.users.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}

	if user.Status != model.UserStatusActive {
		return nil, ErrUserDisabled
	}

	if !auth.VerifyPassword(password, user.PasswordHash) {
		return nil, ErrInvalidCredentials
	}

	role := user.Role
	if strings.TrimSpace(role) == "" {
		role = model.UserRoleUser
	}
	token, expiresAt, err := s.jwt.GenerateToken(user.ID, user.Username, role)
	if err != nil {
		return nil, err
	}

	return &AuthResult{
		Token:     token,
		ExpiresAt: expiresAt,
		User:      user,
	}, nil
}

// GetProfile 按当前登录用户 ID 查询资料。
func (s *AuthService) GetProfile(ctx context.Context, userID string) (*model.User, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	return user, nil
}
