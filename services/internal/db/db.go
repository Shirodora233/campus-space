package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
)

func EnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func HashPassword(raw string) string {
	salt := EnvOr("PASSWORD_SALT", "campus-space-sztu-2026")
	sum := sha256.Sum256([]byte(salt + ":" + raw))
	return hex.EncodeToString(sum[:])
}

func OpenMySQL(ctx context.Context) (*sql.DB, error) {
	dsn := EnvOr("MYSQL_DSN", "campus:campus2026@tcp(mysql.data-infra.svc.cluster.local:3306)/campus_space?parseTime=true&charset=utf8mb4&loc=Local")
	var conn *sql.DB
	var err error
	for i := 0; i < 30; i++ {
		conn, err = sql.Open("mysql", dsn)
		if err == nil {
			conn.SetMaxOpenConns(20)
			conn.SetMaxIdleConns(5)
			conn.SetConnMaxLifetime(5 * time.Minute)
			pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			err = conn.PingContext(pingCtx)
			cancel()
			if err == nil {
				return conn, nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	return nil, fmt.Errorf("connect mysql failed: %w", err)
}

func OpenRedis(ctx context.Context) *redis.Client {
	addr := EnvOr("REDIS_ADDR", "redis.data-infra.svc.cluster.local:6379")
	pass := os.Getenv("REDIS_PASSWORD")
	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     pass,
		DB:           0,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})
	_ = rdb.Ping(ctx).Err()
	return rdb
}

func EnsureSchema(ctx context.Context, conn *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			username VARCHAR(64) NOT NULL UNIQUE,
			display_name VARCHAR(64) NOT NULL,
			role VARCHAR(16) NOT NULL DEFAULT 'student',
			password_hash VARCHAR(128) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS spaces (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			code VARCHAR(32) NOT NULL UNIQUE,
			name VARCHAR(128) NOT NULL,
			building VARCHAR(64) NOT NULL,
			category VARCHAR(32) NOT NULL,
			capacity INT NOT NULL DEFAULT 1,
			facilities VARCHAR(255) NOT NULL DEFAULT '',
			status VARCHAR(16) NOT NULL DEFAULT 'open',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS reservations (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			user_id BIGINT NOT NULL,
			username VARCHAR(64) NOT NULL,
			space_id BIGINT NOT NULL,
			space_name VARCHAR(128) NOT NULL,
			reserve_date VARCHAR(16) NOT NULL,
			time_slot VARCHAR(32) NOT NULL,
			purpose VARCHAR(160) NOT NULL DEFAULT '日常自习',
			status VARCHAR(16) NOT NULL DEFAULT 'confirmed',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_space_date_slot (space_id, reserve_date, time_slot, status),
			INDEX idx_user_id (user_id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS notifications (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			user_id BIGINT NOT NULL,
			username VARCHAR(64) NOT NULL,
			event_type VARCHAR(32) NOT NULL,
			message VARCHAR(255) NOT NULL,
			handled_by_pod VARCHAR(128) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_notify_user (user_id, created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}

	for _, s := range stmts {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return err
		}
	}

	// Seed default demo users
	_, _ = conn.ExecContext(ctx,
		`INSERT IGNORE INTO users (username, display_name, role, password_hash) VALUES
		('20230001', '张同学 (演示账号)', 'student', ?),
		('admin', '场地管理员', 'admin', ?)`,
		HashPassword("123456"),
		HashPassword("admin123"),
	)

	// Seed 8 realistic campus study rooms & venues
	_, _ = conn.ExecContext(ctx,
		`INSERT IGNORE INTO spaces (code, name, building, category, capacity, facilities, status) VALUES
		('LIB-301', '图书馆三楼静音自习区', '图书馆', '自习室', 40, '独立台灯 · 插座全覆盖 · 千兆Wi-Fi', 'open'),
		('LIB-402', '图书馆四楼考研专座区', '图书馆', '自习室', 24, '隔板单座 · 静音环境 · 饮水机', 'open'),
		('C1-205', '公共教学楼 C1-205 研讨室', '公共教学楼 C1', '研讨室', 8, '85寸智慧白板 · 无线投屏 · 空调', 'open'),
		('C1-308', '公共教学楼 C1-308 翻转教室', '公共教学楼 C1', '研讨室', 12, '分组圆桌 · 投影仪 · 麦克风', 'open'),
		('B2-410', '大数据与互联网学院创新空间', 'B2 学院楼', '实验室', 16, '双屏工位 · 校园万兆内网 · 会议桌', 'open'),
		('B2-502', '云计算与边缘计算开放实验室', 'B2 学院楼', '实验室', 10, '边缘网关设备 · 实验台 · 电源排插', 'open'),
		('ACT-101', '学生活动中心路演厅', '学生活动中心', '多功能厅', 30, 'LED大屏 · 音响系统 · 答辩讲台', 'open'),
		('LIB-508', '图书馆五楼阳光朗读/线上答辩间', '图书馆', '静音舱', 4, '隔音玻璃 · 补光灯 · 高速网络', 'open')`,
	)

	return nil
}
