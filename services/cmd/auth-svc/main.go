package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"campus-space/internal/db"
	"campus-space/internal/obs"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

const serviceName = "auth-svc"

type Claims struct {
	UserID      int64  `json:"uid"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	jwt.RegisteredClaims
}

type Server struct {
	mysql     *sql.DB
	rdb       *redis.Client
	jwtSecret []byte
}

func main() {
	ctx := context.Background()
	mysqlDB, err := db.OpenMySQL(ctx)
	if err != nil {
		obs.LogJSON(serviceName, "FATAL", "mysql_init_failed", map[string]any{"err": err.Error()})
		panic(err)
	}
	if err := db.EnsureSchema(ctx, mysqlDB); err != nil {
		obs.LogJSON(serviceName, "FATAL", "schema_init_failed", map[string]any{"err": err.Error()})
		panic(err)
	}
	rdb := db.OpenRedis(ctx)
	srv := &Server{
		mysql:     mysqlDB,
		rdb:       rdb,
		jwtSecret: []byte(db.EnvOr("JWT_SECRET", "campus-space-jwt-secret-2026")),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", obs.Instrument(serviceName, "/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := srv.mysql.PingContext(r.Context()); err != nil {
			obs.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unhealthy", "err": err.Error()})
			return
		}
		obs.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName, "pod": obs.PodName()})
	}))
	mux.Handle("/metrics", obs.MetricsHandler())
	mux.HandleFunc("/api/auth/health", obs.Instrument(serviceName, "/api/auth/health", func(w http.ResponseWriter, r *http.Request) {
		obs.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName, "pod": obs.PodName()})
	}))
	mux.HandleFunc("/api/auth/register", obs.Instrument(serviceName, "/api/auth/register", srv.handleRegister))
	mux.HandleFunc("/api/auth/login", obs.Instrument(serviceName, "/api/auth/login", srv.handleLogin))
	mux.HandleFunc("/api/auth/me", obs.Instrument(serviceName, "/api/auth/me", srv.handleMe))
	mux.HandleFunc("/api/auth/logout", obs.Instrument(serviceName, "/api/auth/logout", srv.handleLogout))

	port := db.EnvOr("PORT", "8001")
	obs.LogJSON(serviceName, "INFO", "server_started", map[string]any{"port": port})
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		panic(err)
	}
}

func (s *Server) signToken(uid int64, username, displayName, role string) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID:      uid,
		Username:    username,
		DisplayName: displayName,
		Role:        role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "campus-space-auth",
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

func (s *Server) parseToken(ctx context.Context, authHeader string) (*Claims, string, error) {
	tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" {
		return nil, "", http.ErrNoCookie
	}
	if s.rdb != nil {
		if exists, _ := s.rdb.Exists(ctx, "jwt:blacklist:"+tokenStr).Result(); exists > 0 {
			return nil, "", jwt.ErrTokenInvalidClaims
		}
	}
	parsed, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		return s.jwtSecret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, "", err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok {
		return nil, "", jwt.ErrTokenInvalidClaims
	}
	return claims, tokenStr, nil
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		obs.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数格式错误"})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if len(req.Username) < 3 || len(req.Password) < 4 {
		obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "学号/用户名至少3位，密码至少4位"})
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}

	res, err := s.mysql.ExecContext(r.Context(),
		`INSERT INTO users (username, display_name, role, password_hash) VALUES (?, ?, 'student', ?)`,
		req.Username, req.DisplayName, db.HashPassword(req.Password),
	)
	if err != nil {
		obs.WriteJSON(w, http.StatusConflict, map[string]string{"error": "该学号/用户名已注册"})
		return
	}
	uid, _ := res.LastInsertId()
	tok, _ := s.signToken(uid, req.Username, req.DisplayName, "student")
	obs.WriteJSON(w, http.StatusCreated, map[string]any{
		"token": tok,
		"user": map[string]any{
			"id":           uid,
			"username":     req.Username,
			"display_name": req.DisplayName,
			"role":         "student",
		},
		"pod": obs.PodName(),
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		obs.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数格式错误"})
		return
	}

	var (
		uid          int64
		displayName  string
		role         string
		passwordHash string
	)
	err := s.mysql.QueryRowContext(r.Context(),
		`SELECT id, display_name, role, password_hash FROM users WHERE username = ?`,
		strings.TrimSpace(req.Username),
	).Scan(&uid, &displayName, &role, &passwordHash)
	if err != nil || passwordHash != db.HashPassword(req.Password) {
		obs.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "用户名或密码错误"})
		return
	}

	tok, err := s.signToken(uid, req.Username, displayName, role)
	if err != nil {
		obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "令牌签发失败"})
		return
	}

	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"user": map[string]any{
			"id":           uid,
			"username":     req.Username,
			"display_name": displayName,
			"role":         role,
		},
		"pod": obs.PodName(),
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	claims, _, err := s.parseToken(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		obs.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录或令牌已失效"})
		return
	}
	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":           claims.UserID,
			"username":     claims.Username,
			"display_name": claims.DisplayName,
			"role":         claims.Role,
		},
		"pod": obs.PodName(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		obs.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	claims, tokenStr, err := s.parseToken(r.Context(), r.Header.Get("Authorization"))
	if err == nil && s.rdb != nil {
		ttl := time.Until(claims.ExpiresAt.Time)
		if ttl > 0 {
			_ = s.rdb.Set(r.Context(), "jwt:blacklist:"+tokenStr, "1", ttl).Err()
		}
	}
	obs.WriteJSON(w, http.StatusOK, map[string]any{"message": "已退出登录", "pod": obs.PodName()})
}
