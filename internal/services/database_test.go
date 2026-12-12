package services

import (
	"database/sql"
	"deltapay/internal/models"
	"errors"
	"testing"
)

func TestAddOrderIsAtomic(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection = one in-memory DB
	s := &Sqlite{db: db}
	defer s.Close()
	if _, err := db.Exec(initSQL); err != nil {
		t.Fatal(err)
	}
	if err := s.AddBeverage("Cola", 150); err != nil {
		t.Fatal(err)
	}
	if err := s.AddResidentReplace(1, 2, "Ben", "123"); err != nil {
		t.Fatal(err)
	}

	err = s.AddOrder([]models.OrderItem{{Name: "Cola", Amount: 2}, {Name: "Club-Mate", Amount: 1}}, 1, 2)
	if !errors.Is(err, ErrUnknownOrderItem) {
		t.Fatalf("want ErrUnknownOrderItem, got %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("partial order saved: %d rows, err %v", n, err)
	}

	if err := s.AddOrder([]models.OrderItem{{Name: "Cola", Amount: 2}}, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("want 1 row, got %d, err %v", n, err)
	}
}
