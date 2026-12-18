package platform

import "testing"

func TestBuildDBPoolConfig(t *testing.T) {
	t.Run("defaults MaxConns to 25 when omitted", func(t *testing.T) {
		cfg, err := BuildDBPoolConfig("postgres://qafia:qafia@localhost:5432/qafia?sslmode=disable")
		if err != nil {
			t.Fatalf("BuildDBPoolConfig failed: %v", err)
		}
		if cfg.MaxConns != 25 {
			t.Fatalf("MaxConns = %d, want 25", cfg.MaxConns)
		}
	})

	t.Run("honors explicit pool_max_conns lower than 25", func(t *testing.T) {
		cfg, err := BuildDBPoolConfig("postgres://qafia:qafia@localhost:5432/qafia?sslmode=disable&pool_max_conns=10")
		if err != nil {
			t.Fatalf("BuildDBPoolConfig failed: %v", err)
		}
		if cfg.MaxConns != 10 {
			t.Fatalf("MaxConns = %d, want 10", cfg.MaxConns)
		}
	})

	t.Run("honors explicit pool_max_conns higher than 25", func(t *testing.T) {
		cfg, err := BuildDBPoolConfig("postgres://qafia:qafia@localhost:5432/qafia?sslmode=disable&pool_max_conns=40")
		if err != nil {
			t.Fatalf("BuildDBPoolConfig failed: %v", err)
		}
		if cfg.MaxConns != 40 {
			t.Fatalf("MaxConns = %d, want 40", cfg.MaxConns)
		}
	})

	t.Run("honors DSN pool_max_conns", func(t *testing.T) {
		cfg, err := BuildDBPoolConfig("host=localhost port=5432 user=qafia dbname=qafia pool_max_conns=8")
		if err != nil {
			t.Fatalf("BuildDBPoolConfig DSN failed: %v", err)
		}
		if cfg.MaxConns != 8 {
			t.Fatalf("MaxConns = %d, want 8", cfg.MaxConns)
		}
	})

	t.Run("rejects invalid database URL", func(t *testing.T) {
		if _, err := BuildDBPoolConfig("postgres://[::1"); err == nil {
			t.Fatal("expected error for invalid URL")
		}
	})
}
