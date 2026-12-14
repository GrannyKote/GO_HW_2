package cache

import (
	"context"
	"github.com/alicebob/miniredis/v2"
	"testing"
)

func TestInitEnvAndPassword(t *testing.T) {
	server := miniredis.RunT(t)
	server.RequireAuth("test-only-password")
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "3")
	t.Setenv("REDIS_PASSWORD", "test-only-password")
	client, err := Init(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.Options().DB != 3 || client.Options().Addr != server.Addr() {
		t.Fatal("env not applied")
	}
	if err = client.Set(context.Background(), "config-test", "ok", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if value, _ := server.DB(3).Get("config-test"); value != "ok" {
		t.Fatal("wrong Redis DB")
	}
	t.Setenv("REDIS_DB", "-1")
	if c, err := Init(context.Background()); err == nil {
		c.Close()
		t.Fatal("negative DB accepted")
	}
	t.Setenv("REDIS_DB", "invalid")
	if c, err := Init(context.Background()); err == nil {
		c.Close()
		t.Fatal("invalid DB accepted")
	}
}
