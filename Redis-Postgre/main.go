package main

import (
    "context"
    "fmt"
    "log"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/redis/go-redis/v9"
)

func main() {
    ctx := context.Background()
    const operations = 1000

    pgDSN := "postgres://bench:benchpassword@127.0.0.1:5433/benchdb?sslmode=disable"
    pgConn, err := pgx.Connect(ctx, pgDSN)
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

    _, err = pgConn.Exec(ctx, `TRUNCATE TABLE kv_bench`)
    if err != nil {
        log.Fatalf("Ошибка очистки таблицы: %v", err)
    }

    rdb := redis.NewClient(&redis.Options{
        Addr: "localhost:6379",
    })
    defer rdb.Close()

    if err := rdb.Ping(ctx).Err(); err != nil {
        log.Fatalf("Ошибка подключения к Redis: %v", err)
    }
    if err := rdb.FlushDB(ctx).Err(); err != nil {
        log.Fatalf("Ошибка очистки Redis: %v", err)
    }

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

    fmt.Printf("Операций на каждый тест: %d\n\n", operations)

    fmt.Printf("ЗАПИСЬ:\n")
    fmt.Printf(" PostgreSQL: %v (%.0f ops/sec)\n", pgWriteDuration, float64(operations)/pgWriteDuration.Seconds())
    fmt.Printf(" Redis:     %v (%.0f ops/sec)\n\n", redisWriteDuration, float64(operations)/redisWriteDuration.Seconds())

    fmt.Printf("ЧТЕНИЕ:\n")
    fmt.Printf(" PostgreSQL: %v (%.0f ops/sec)\n", pgReadDuration, float64(operations)/pgReadDuration.Seconds())
    fmt.Printf(" Redis:     %v (%.0f ops/sec)\n", redisReadDuration, float64(operations)/redisReadDuration.Seconds())
}