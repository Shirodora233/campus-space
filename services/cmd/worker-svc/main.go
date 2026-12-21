package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"campus-space/internal/db"
	"campus-space/internal/obs"

	"github.com/golang-jwt/jwt/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/redis/go-redis/v9"
)

const serviceName = "worker-svc"

var (
	eventsProcessed = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "campus_worker_events_processed_total",
			Help: "Total async reservation events processed by worker-svc.",
		},
		[]string{"event_type"},
	)
	queueLengthGauge = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "campus_worker_queue_length",
		Help: "Current length of Redis campus:events queue.",
	})
)

type Claims struct {
	UserID   int64  `json:"uid"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

type EventPayload struct {
	EventType   string `json:"event_type"`
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	SpaceName   string `json:"space_name"`
	ReserveDate string `json:"reserve_date"`
	TimeSlot    string `json:"time_slot"`
	Reservation int64  `json:"reservation"`
}

type Notification struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	Username     string    `json:"username"`
	EventType    string    `json:"event_type"`
	Message      string    `json:"message"`
	HandledByPod string    `json:"handled_by_pod"`
	CreatedAt    time.Time `json:"created_at"`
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

	go srv.consumeLoop(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", obs.Instrument(serviceName, "/healthz", func(w http.ResponseWriter, r *http.Request) {
		obs.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName, "pod": obs.PodName()})
	}))
	mux.Handle("/metrics", obs.MetricsHandler())
	mux.HandleFunc("/api/worker/health", obs.Instrument(serviceName, "/api/worker/health", func(w http.ResponseWriter, r *http.Request) {
		obs.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName, "pod": obs.PodName()})
	}))
	mux.HandleFunc("/api/worker/notifications", obs.Instrument(serviceName, "/api/worker/notifications", srv.handleNotifications))
	mux.HandleFunc("/api/worker/stats", obs.Instrument(serviceName, "/api/worker/stats", srv.handleStats))

	port := db.EnvOr("PORT", "8003")
	obs.LogJSON(serviceName, "INFO", "server_started", map[string]any{"port": port})
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		panic(err)
	}
}

func (s *Server) consumeLoop(ctx context.Context) {
	pod := obs.PodName()
	for {
		if qLen, err := s.rdb.LLen(ctx, "campus:events").Result(); err == nil {
			queueLengthGauge.Set(float64(qLen))
		}
		res, err := s.rdb.BRPop(ctx, 5*time.Second, "campus:events").Result()
		if err != nil {
			if err != redis.Nil {
				time.Sleep(2 * time.Second)
			}
			continue
		}
		if len(res) < 2 {
			continue
		}
		var ev EventPayload
		if err := json.Unmarshal([]byte(res[1]), &ev); err != nil {
			obs.LogJSON(serviceName, "WARN", "invalid_event_payload", map[string]any{"err": err.Error()})
			continue
		}

		msg := fmt.Sprintf("预约确认：%s 已成功预约【%s】(%s %s)", ev.DisplayName, ev.SpaceName, ev.ReserveDate, ev.TimeSlot)
		if ev.EventType == "reservation_canceled" {
			msg = fmt.Sprintf("取消通知：%s 已取消【%s】(%s %s) 的预约", ev.DisplayName, ev.SpaceName, ev.ReserveDate, ev.TimeSlot)
		}

		if _, err := s.mysql.ExecContext(ctx,
			`INSERT INTO notifications (user_id, username, event_type, message, handled_by_pod) VALUES (?, ?, ?, ?, ?)`,
			ev.UserID, ev.Username, ev.EventType, msg, pod,
		); err != nil {
			obs.LogJSON(serviceName, "ERROR", "insert_notification_failed", map[string]any{"err": err.Error()})
			continue
		}

		eventsProcessed.WithLabelValues(ev.EventType).Inc()
		_ = s.rdb.HIncrBy(ctx, "campus:worker:counters", ev.EventType, 1).Err()
		obs.LogJSON(serviceName, "INFO", "event_processed", map[string]any{
			"event_type":  ev.EventType,
			"reservation": ev.Reservation,
			"username":    ev.Username,
		})
	}
}

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	tokenStr := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	var userID int64
	if tokenStr != "" {
		parsed, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
			return s.jwtSecret, nil
		})
		if err == nil && parsed.Valid {
			if c, ok := parsed.Claims.(*Claims); ok {
				userID = c.UserID
			}
		}
	}

	var rows *sql.Rows
	var err error
	if userID > 0 {
		rows, err = s.mysql.QueryContext(r.Context(),
			`SELECT id, user_id, username, event_type, message, handled_by_pod, created_at
			 FROM notifications WHERE user_id = ? ORDER BY id DESC LIMIT 30`, userID)
	} else {
		rows, err = s.mysql.QueryContext(r.Context(),
			`SELECT id, user_id, username, event_type, message, handled_by_pod, created_at
			 FROM notifications ORDER BY id DESC LIMIT 15`)
	}
	if err != nil {
		obs.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询通知失败"})
		return
	}
	defer rows.Close()

	list := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if rows.Scan(&n.ID, &n.UserID, &n.Username, &n.EventType, &n.Message, &n.HandledByPod, &n.CreatedAt) == nil {
			list = append(list, n)
		}
	}
	obs.WriteJSON(w, http.StatusOK, map[string]any{"notifications": list, "pod": obs.PodName()})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	var totalNotifications int
	_ = s.mysql.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notifications`).Scan(&totalNotifications)
	qLen, _ := s.rdb.LLen(r.Context(), "campus:events").Result()
	counters, _ := s.rdb.HGetAll(r.Context(), "campus:worker:counters").Result()
	obs.WriteJSON(w, http.StatusOK, map[string]any{
		"total_notifications": totalNotifications,
		"queue_length":        qLen,
		"event_counters":      counters,
		"pod":                 obs.PodName(),
	})
}
