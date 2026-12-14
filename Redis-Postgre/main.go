package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

type Metrics struct {
	Operations     int
	PGWriteTime    time.Duration
	PGWriteOps     float64
	PGReadTime     time.Duration
	PGReadOps      float64
	PGTableSize    string
	RedisWriteTime time.Duration
	RedisWriteOps  float64
	RedisReadTime  time.Duration
	RedisReadOps   float64
	RedisKeysCount int64
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}

func main() {
	ctx := context.Background()
	const operations = 1000

	pgHost := getEnv("PG_HOST", "127.0.0.1")
	pgPort := getEnv("PG_PORT", "5433")
	redisAddr := getEnv("REDIS_ADDR", "127.0.0.1:6379")

	pgDSN := fmt.Sprintf("postgres://bench:benchpassword@%s:%s/benchdb?sslmode=disable", pgHost, pgPort)

	var pgConn *pgx.Conn
	var err error
	for i := 0; i < 15; i++ {
		pgConn, err = pgx.Connect(ctx, pgDSN)
		if err == nil {
			break
		}
		log.Println("Ожидание запуска PostgreSQL...")
		time.Sleep(1 * time.Second)
	}
	if err != nil {
		log.Fatalf("Ошибка подключения к Postgres: %v", err)
	}
	defer pgConn.Close(ctx)

	_, err = pgConn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS kv_bench (
			k TEXT PRIMARY KEY,
			v TEXT NOT NULL
		)
	`)
	if err != nil {
		log.Fatalf("Ошибка создания таблицы: %v", err)
	}
	_, _ = pgConn.Exec(ctx, `TRUNCATE TABLE kv_bench`)

	rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer rdb.Close()

	for i := 0; i < 15; i++ {
		if err = rdb.Ping(ctx).Err(); err == nil {
			break
		}
		log.Println("Ожидание запуска Redis...")
		time.Sleep(1 * time.Second)
	}
	if err != nil {
		log.Fatalf("Ошибка подключения к Redis: %v", err)
	}
	_ = rdb.FlushDB(ctx).Err()

	startPGWrite := time.Now()
	for i := 0; i < operations; i++ {
		key := fmt.Sprintf("key:%d", i)
		val := fmt.Sprintf("value-%d", i)
		_, err := pgConn.Exec(ctx, `
			INSERT INTO kv_bench (k, v) VALUES ($1, $2)
			ON CONFLICT (k) DO UPDATE SET v = EXCLUDED.v
		`, key, val)
		if err != nil {
			log.Fatalf("Ошибка записи в Postgres: %v", err)
		}
	}
	pgWriteDuration := time.Since(startPGWrite)

	startRedisWrite := time.Now()
	for i := 0; i < operations; i++ {
		key := fmt.Sprintf("key:%d", i)
		val := fmt.Sprintf("value-%d", i)
		if err := rdb.Set(ctx, key, val, 0).Err(); err != nil {
			log.Fatalf("Ошибка записи в Redis: %v", err)
		}
	}
	redisWriteDuration := time.Since(startRedisWrite)

	startPGRead := time.Now()
	for i := 0; i < operations; i++ {
		key := fmt.Sprintf("key:%d", i)
		var val string
		if err := pgConn.QueryRow(ctx, `SELECT v FROM kv_bench WHERE k = $1`, key).Scan(&val); err != nil {
			log.Fatalf("Ошибка чтения из Postgres: %v", err)
		}
	}
	pgReadDuration := time.Since(startPGRead)

	startRedisRead := time.Now()
	for i := 0; i < operations; i++ {
		key := fmt.Sprintf("key:%d", i)
		if _, err := rdb.Get(ctx, key).Result(); err != nil {
			log.Fatalf("Ошибка чтения из Redis: %v", err)
		}
	}
	redisReadDuration := time.Since(startRedisRead)

	var pgTableSize string
	_ = pgConn.QueryRow(ctx, `SELECT pg_size_pretty(pg_total_relation_size('kv_bench'))`).Scan(&pgTableSize)
	redisKeysCount, _ := rdb.DBSize(ctx).Result()

	m := Metrics{
		Operations:     operations,
		PGWriteTime:    pgWriteDuration,
		PGWriteOps:     float64(operations) / pgWriteDuration.Seconds(),
		PGReadTime:     pgReadDuration,
		PGReadOps:      float64(operations) / pgReadDuration.Seconds(),
		PGTableSize:    pgTableSize,
		RedisWriteTime: redisWriteDuration,
		RedisWriteOps:  float64(operations) / redisWriteDuration.Seconds(),
		RedisReadTime:  redisReadDuration,
		RedisReadOps:   float64(operations) / redisReadDuration.Seconds(),
		RedisKeysCount: redisKeysCount,
	}

	fmt.Printf("=== РЕЗУЛЬТАТЫ ТЕСТА (%d операций) ===\n", m.Operations)
	fmt.Printf("PostgreSQL | Запись: %v (%.0f ops/sec) | Чтение: %v (%.0f ops/sec) | Размер таблицы: %s\n",
		m.PGWriteTime, m.PGWriteOps, m.PGReadTime, m.PGReadOps, m.PGTableSize)
	fmt.Printf("Redis      | Запись: %v (%.0f ops/sec) | Чтение: %v (%.0f ops/sec) | Ключей в БД: %d\n",
		m.RedisWriteTime, m.RedisWriteOps, m.RedisReadTime, m.RedisReadOps, m.RedisKeysCount)

	http.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "# HELP bench_postgres_write_ops_per_sec Скорость записи в PostgreSQL (ops/sec)\n")
		fmt.Fprintf(w, "# TYPE bench_postgres_write_ops_per_sec gauge\n")
		fmt.Fprintf(w, "bench_postgres_write_ops_per_sec %.2f\n\n", m.PGWriteOps)

		fmt.Fprintf(w, "# HELP bench_postgres_read_ops_per_sec Скорость чтения из PostgreSQL (ops/sec)\n")
		fmt.Fprintf(w, "# TYPE bench_postgres_read_ops_per_sec gauge\n")
		fmt.Fprintf(w, "bench_postgres_read_ops_per_sec %.2f\n\n", m.PGReadOps)

		fmt.Fprintf(w, "# HELP bench_redis_write_ops_per_sec Скорость записи в Redis (ops/sec)\n")
		fmt.Fprintf(w, "# TYPE bench_redis_write_ops_per_sec gauge\n")
		fmt.Fprintf(w, "bench_redis_write_ops_per_sec %.2f\n\n", m.RedisWriteOps)

		fmt.Fprintf(w, "# HELP bench_redis_read_ops_per_sec Скорость чтения из Redis (ops/sec)\n")
		fmt.Fprintf(w, "# TYPE bench_redis_read_ops_per_sec gauge\n")
		fmt.Fprintf(w, "bench_redis_read_ops_per_sec %.2f\n\n", m.RedisReadOps)

		fmt.Fprintf(w, "# HELP bench_redis_keys_total Количество ключей в Redis\n")
		fmt.Fprintf(w, "# TYPE bench_redis_keys_total gauge\n")
		fmt.Fprintf(w, "bench_redis_keys_total %d\n", m.RedisKeysCount)
	})

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "Бенчмарк завершён!\n\n")
		fmt.Fprintf(w, "PostgreSQL: запись %.0f ops/sec, чтение %.0f ops/sec (размер таблицы: %s)\n", m.PGWriteOps, m.PGReadOps, m.PGTableSize)
		fmt.Fprintf(w, "Redis:      запись %.0f ops/sec, чтение %.0f ops/sec (ключей в БД: %d)\n\n", m.RedisWriteOps, m.RedisReadOps, m.RedisKeysCount)
		fmt.Fprintf(w, "Prometheus-метрики доступны по адресу: /metrics\n")
	})

	log.Println("Сервер метрик запущен на порту :8080 (http://localhost:8080/metrics)")
	log.Fatal(http.ListenAndServe(":8080", nil))
}