package mysqlrepo

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestRepositoryProfileLifecycleIntegration(t *testing.T) {
	db := integrationDB(t)
	repository := New(db, 3*time.Second)
	userID := int64(800000000000000000 + time.Now().UnixNano()%100000000)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM user_profile WHERE id = ?`, userID) })
	if err := repository.Initialize(ctx, userID, "资料集成测试"); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if err := repository.Initialize(ctx, userID, "资料集成测试"); err != nil {
		t.Fatalf("idempotent Initialize() error = %v", err)
	}
	if _, err := repository.GetSummary(ctx, userID); err == nil {
		t.Fatal("pending profile should not be returned")
	}
	if err := repository.Activate(ctx, userID); err != nil {
		t.Fatalf("Activate() error = %v", err)
	}
	if err := repository.Activate(ctx, userID); err != nil {
		t.Fatalf("idempotent Activate() error = %v", err)
	}
	summary, err := repository.GetSummary(ctx, userID)
	if err != nil {
		t.Fatalf("GetSummary() error = %v", err)
	}
	if summary.UserID != userID || summary.Nickname != "资料集成测试" || summary.CreditScore != 60 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	deleted, err := repository.DeletePending(ctx, userID)
	if err != nil || deleted {
		t.Fatalf("active profile must not be deleted: deleted=%v err=%v", deleted, err)
	}
}

func integrationDB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TIGERCLUB_INTEGRATION") != "1" {
		t.Skip("set TIGERCLUB_INTEGRATION=1 to run MySQL integration tests")
	}
	dsn := os.Getenv("TIGERCLUB_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = "tiger:tiger@tcp(127.0.0.1:3306)/tigerclub?parseTime=true&charset=utf8mb4&loc=Local"
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("database unavailable: %v", err)
	}
	return db
}
