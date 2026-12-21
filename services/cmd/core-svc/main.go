package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"campus-space/internal/db"
	"campus-space/internal/obs"

	"github.com/golang-jwt/jwt/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/redis/go-redis/v9"
)

const serviceName = "core-svc"

var (
	cacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "campus_cache_hits_total",
		Help: "Redis cache hits for study space queries.",
	})
	cacheMisses = promauto.NewCounter(prometheus.CounterOpts{
		Name: "campus_cache_misses_total",
		Help: "Redis cache misses for study space queries.",
	})
	reservationsCreated = promauto.NewCounter(prometheus.CounterOpts{
		Name: "campus_reservations_created_total",
		Help: "Total number of study room reservations created.",
	})
	reservationsCanceled = promauto.NewCounter(prometheus.CounterOpts{
		Name: "campus_reservations_canceled_total",
		Help: "Total number of study room reservations canceled.",
	})
)

type Claims struct {
	UserID      int64  `json:"uid"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	jwt.RegisteredClaims
}

type SpaceItem struct {
	ID         int64  `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Building   string `json:"building"`
	Category   string `json:"category"`
	Capacity   int    `json:"capacity"`
	Booked     int    `json:"booked"`
	Available  int    `json:"available"`
	Facilities string `json:"facilities"`
	Status     string `json:"status"`
}

type ReservationItem struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	Username    string    `json:"username"`
	SpaceID     int64     `json:"space_id"`
	SpaceName   string    `json:"space_name"`
	ReserveDate string    `json:"reserve_date"`
	TimeSlot    string    `json:"time_slot"`
	Purpose     string    `json:"purpose"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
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
	mux.HandleFunc("/api/core/health", obs.Instrument(serviceName, "/api/core/health", func(w http.ResponseWriter, r *http.Request) {
		obs.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName, "pod": obs.PodName()})
	}))
	mux.HandleFunc("/api/core/spaces", obs.Instrument(serviceName, "/api/core/spaces", srv.handleSpaces))
	mux.HandleFunc("/api/core/reservations", obs.Instrument(serviceName, "/api/core/reservations", srv.handleReservations))
	mux.HandleFunc("/api/core/reservations/", obs.Instrument(serviceName, "/api/core/reservations/:id", srv.handleReservationByID))
	mux.HandleFunc("/api/core/stats", obs.Instrument(serviceName, "/api/core/stats", srv.handleStats))
	mux.HandleFunc("/api/core/stress", obs.Instrument(serviceName, "/api/core/stress", srv.handleStress))

	port := db.EnvOr("PORT", "8002")
	obs.LogJSON(serviceName, "INFO", "server_started", map[string]any{"port": port})
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		panic(err)
	}
}

func (s *Server) authenticate(r *http.Request) (*Claims, error) {
	tokenStr := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if tokenStr == "" {
		return nil, http.ErrNoCookie
	}
	if s.rdb != nil {
		if exists, _ := s.rdb.Exists(r.Context(), "jwt:blacklist:"+tokenStr).Result(); exists > 0 {
			return nil, jwt.ErrTokenInvalidClaims
		}
	}
	parsed, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		return s.jwtSecret, nil
	})
	if err != nil || !parsed.Valid {
		return nil, err
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

func (s *Server) handleSpaces(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	slot := r.URL.Query().Get("slot")
	if slot == "" {
		slot = "14:00-17:00"
	}
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	cacheKey := fmt.Sprintf("spaces:%s:%s:%s", date, slot, category)

	if s.rdb != nil {
		if cached, err := s.rdb.Get(r.Context(), cacheKey).Result(); err == nil && cached != "" {
			var items []SpaceItem
			if json.Unmarshal([]byte(cached), &items) == nil {
				cacheHits.Inc()
				obs.WriteJSON(w, http.StatusOK, map[string]any{
					"date":   date,
					"slot":   slot,
					"cache":  "HIT",
					"pod":    obs.PodName(),
					"spaces": items,
				})
				return
			}
		}
	}

	cacheMisses.Inc()
	query := `
		SELECT s.id, s.code, s.name, s.building, s.category, s.capacity, s.facilities, s.status,
		       COALESCE(SUM(CASE WHEN r.status = 'confirmed' THEN 1 ELSE 0 END), 0) AS booked
		FROM spaces s
		LEFT JOIN reservations r
		  ON s.id = r.space_id AND r.reserve_date = ? AND r.time_slot = ? AND r.status = 'confirmed'
		WHERE (? = '' OR s.category = ?)
		GROUP BY s.id
		ORDER BY s.id ASC`
	rows, err := s.mysql.QueryContext(r.Context(), query, date, slot, category, category)
	if err != nil {
		obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询场地失败"})
		return
	}
	defer rows.Close()

	items := make([]SpaceItem, 0, 8)
	for rows.Next() {
		var it SpaceItem
		if err := rows.Scan(&it.ID, &it.Code, &it.Name, &it.Building, &it.Category, &it.Capacity, &it.Facilities, &it.Status, &it.Booked); err == nil {
			it.Available = it.Capacity - it.Booked
			if it.Available < 0 {
				it.Available = 0
			}
			items = append(items, it)
		}
	}

	if s.rdb != nil {
		if b, err := json.Marshal(items); err == nil {
			_ = s.rdb.Set(r.Context(), cacheKey, b, 20*time.Second).Err()
		}
	}

	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"date":   date,
		"slot":   slot,
		"cache":  "MISS",
		"pod":    obs.PodName(),
		"spaces": items,
	})
}

func (s *Server) invalidateSpaceCache(ctx context.Context, date, slot string) {
	if s.rdb == nil {
		return
	}
	iter := s.rdb.Scan(ctx, 0, fmt.Sprintf("spaces:%s:%s:*", date, slot), 50).Iterator()
	for iter.Next(ctx) {
		_ = s.rdb.Del(ctx, iter.Val()).Err()
	}
}

func (s *Server) publishEvent(ctx context.Context, payload map[string]any) {
	if s.rdb == nil {
		return
	}
	b, err := json.Marshal(payload)
	if err == nil {
		_ = s.rdb.LPush(ctx, "campus:events", b).Err()
	}
}

func (s *Server) handleReservations(w http.ResponseWriter, r *http.Request) {
	claims, err := s.authenticate(r)
	if err != nil {
		obs.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录账号"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		rows, err := s.mysql.QueryContext(r.Context(),
			`SELECT id, user_id, username, space_id, space_name, reserve_date, time_slot, purpose, status, created_at
			 FROM reservations WHERE user_id = ? ORDER BY id DESC LIMIT 50`, claims.UserID)
		if err != nil {
			obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询预约记录失败"})
			return
		}
		defer rows.Close()
		list := make([]ReservationItem, 0)
		for rows.Next() {
			var it ReservationItem
			if rows.Scan(&it.ID, &it.UserID, &it.Username, &it.SpaceID, &it.SpaceName, &it.ReserveDate, &it.TimeSlot, &it.Purpose, &it.Status, &it.CreatedAt) == nil {
				list = append(list, it)
			}
		}
		obs.WriteJSON(w, http.StatusOK, map[string]any{"reservations": list, "pod": obs.PodName()})

	case http.MethodPost:
		var req struct {
			SpaceID     int64  `json:"space_id"`
			ReserveDate string `json:"reserve_date"`
			TimeSlot    string `json:"time_slot"`
			Purpose     string `json:"purpose"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "预约参数格式错误"})
			return
		}
		if req.SpaceID <= 0 || req.ReserveDate == "" || req.TimeSlot == "" {
			obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择场地、日期和时段"})
			return
		}
		if strings.TrimSpace(req.Purpose) == "" {
			req.Purpose = "日常自习 / 小组研讨"
		}

		tx, err := s.mysql.BeginTx(r.Context(), nil)
		if err != nil {
			obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "开启事务失败"})
			return
		}
		defer tx.Rollback()

		var spaceName string
		var capacity int
		if err := tx.QueryRowContext(r.Context(),
			`SELECT name, capacity FROM spaces WHERE id = ? FOR UPDATE`, req.SpaceID,
		).Scan(&spaceName, &capacity); err != nil {
			obs.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "目标场地不存在"})
			return
		}

		var dup int
		_ = tx.QueryRowContext(r.Context(),
			`SELECT COUNT(*) FROM reservations WHERE user_id = ? AND space_id = ? AND reserve_date = ? AND time_slot = ? AND status = 'confirmed'`,
			claims.UserID, req.SpaceID, req.ReserveDate, req.TimeSlot,
		).Scan(&dup)
		if dup > 0 {
			obs.WriteJSON(w, http.StatusConflict, map[string]string{"error": "您已预约该时段此场地，请勿重复提交"})
			return
		}

		var booked int
		_ = tx.QueryRowContext(r.Context(),
			`SELECT COUNT(*) FROM reservations WHERE space_id = ? AND reserve_date = ? AND time_slot = ? AND status = 'confirmed'`,
			req.SpaceID, req.ReserveDate, req.TimeSlot,
		).Scan(&booked)
		if booked >= capacity {
			obs.WriteJSON(w, http.StatusConflict, map[string]string{"error": "该时段名额已满"})
			return
		}

		res, err := tx.ExecContext(r.Context(),
			`INSERT INTO reservations (user_id, username, space_id, space_name, reserve_date, time_slot, purpose, status)
			 VALUES (?, ?, ?, ?, ?, ?, ?, 'confirmed')`,
			claims.UserID, claims.Username, req.SpaceID, spaceName, req.ReserveDate, req.TimeSlot, req.Purpose,
		)
		if err != nil {
			obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "创建预约失败"})
			return
		}
		if err := tx.Commit(); err != nil {
			obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "提交事务失败"})
			return
		}

		rid, _ := res.LastInsertId()
		reservationsCreated.Inc()
		s.invalidateSpaceCache(r.Context(), req.ReserveDate, req.TimeSlot)
		s.publishEvent(r.Context(), map[string]any{
			"event_type":   "reservation_created",
			"user_id":      claims.UserID,
			"username":     claims.Username,
			"display_name": claims.DisplayName,
			"space_name":   spaceName,
			"reserve_date": req.ReserveDate,
			"time_slot":    req.TimeSlot,
			"reservation":  rid,
		})

		obs.WriteJSON(w, http.StatusCreated, map[string]any{
			"id":      rid,
			"message": "预约成功，异步确认通知已入队",
			"pod":     obs.PodName(),
		})

	default:
		obs.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleReservationByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		obs.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	claims, err := s.authenticate(r)
	if err != nil {
		obs.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录账号"})
		return
	}
	idStr := strings.TrimPrefix(r.URL.Path, "/api/core/reservations/")
	rid, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || rid <= 0 {
		obs.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的预约编号"})
		return
	}

	var spaceName, reserveDate, timeSlot string
	err = s.mysql.QueryRowContext(r.Context(),
		`SELECT space_name, reserve_date, time_slot FROM reservations WHERE id = ? AND user_id = ? AND status = 'confirmed'`,
		rid, claims.UserID,
	).Scan(&spaceName, &reserveDate, &timeSlot)
	if err != nil {
		obs.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "未找到可取消的有效预约"})
		return
	}

	_, _ = s.mysql.ExecContext(r.Context(),
		`UPDATE reservations SET status = 'canceled' WHERE id = ? AND user_id = ?`, rid, claims.UserID)
	reservationsCanceled.Inc()
	s.invalidateSpaceCache(r.Context(), reserveDate, timeSlot)
	s.publishEvent(r.Context(), map[string]any{
		"event_type":   "reservation_canceled",
		"user_id":      claims.UserID,
		"username":     claims.Username,
		"display_name": claims.DisplayName,
		"space_name":   spaceName,
		"reserve_date": reserveDate,
		"time_slot":    timeSlot,
		"reservation":  rid,
	})

	obs.WriteJSON(w, http.StatusOK, map[string]any{"message": "已取消预约", "id": rid, "pod": obs.PodName()})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	var totalSpaces, totalSeats, activeReservations, totalUsers int
	_ = s.mysql.QueryRowContext(r.Context(), `SELECT COUNT(*), COALESCE(SUM(capacity),0) FROM spaces`).Scan(&totalSpaces, &totalSeats)
	_ = s.mysql.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM reservations WHERE status='confirmed'`).Scan(&activeReservations)
	_ = s.mysql.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM users`).Scan(&totalUsers)

	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"total_spaces":        totalSpaces,
		"total_seats":         totalSeats,
		"active_reservations": activeReservations,
		"total_users":         totalUsers,
		"pod":                 obs.PodName(),
		"timestamp":           time.Now().Format(time.RFC3339),
	})
}

// Controlled CPU workload endpoint to reliably demonstrate K3s HPA auto-scaling during load tests.
func (s *Server) handleStress(w http.ResponseWriter, r *http.Request) {
	rounds, _ := strconv.Atoi(r.URL.Query().Get("rounds"))
	if rounds <= 0 {
		rounds = 25000
	}
	if rounds > 150000 {
		rounds = 150000
	}
	start := time.Now()
	acc := sha256.Sum256([]byte("campus-space-hpa-demo"))
	for i := 0; i < rounds; i++ {
		acc = sha256.Sum256(acc[:])
	}
	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"pod":        obs.PodName(),
		"rounds":     rounds,
		"digest":     hex.EncodeToString(acc[:8]),
		"latency_ms": float64(time.Since(start).Microseconds()) / 1000.0,
	})
}
