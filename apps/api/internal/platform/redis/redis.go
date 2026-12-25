package redis

import (
	"context"
	"fmt"
	"strings"

	goredis "github.com/redis/go-redis/v9"
)

func Connect(ctx context.Context, redisURL string) (*goredis.Client, error) {
	var options *goredis.Options
	var err error

	if strings.Contains(redisURL, "://") {
		options, err = goredis.ParseURL(redisURL)
		if err != nil {
			return nil, fmt.Errorf("parse Redis URL: %w", err)
		}
	} else {
		options = &goredis.Options{
			Addr: redisURL,
		}
	}

	client := goredis.NewClient(options)

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("connect to Redis: %w", err)
	}

	return client, nil
}
