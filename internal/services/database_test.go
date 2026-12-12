package services

import (
	"database/sql"
	"deltapay/internal/models"
	"errors"
	"fmt"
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

func TestGetOrdersFilters(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	s := &Sqlite{db: db}
	defer s.Close()
	if _, err := db.Exec(initSQL); err != nil {
		t.Fatal(err)
	}
	if err := s.AddBeverage("Cola", 150); err != nil {
		t.Fatal(err)
	}
	for i, n := range []string{"Ben", "Anna_Maria"} {
		if err := s.AddResidentReplace(1, i, n, "1"); err != nil {
			t.Fatal(err)
		}
		if err := s.AddOrder([]models.OrderItem{{Name: "Cola", Amount: 1}}, 1, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE orders SET date = CASE id WHEN 1 THEN '2026-12-10 23:30:00' ELSE '2026-12-11 08:00:00' END`); err != nil {
		t.Fatal(err)
	}
	check := func(name, from, to string, want ...string) {
		t.Helper()
		got, err := s.GetOrders(1, "", false, "", name, from, to)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, o := range got {
			names = append(names, o.Resident)
		}
		if fmt.Sprint(names) != fmt.Sprint(want) {
			t.Fatalf("name=%q from=%q to=%q: got %v, want %v", name, from, to, names, want)
		}
	}
	check("", "", "", "Ben", "Anna_Maria")
	check("bEN", "", "", "Ben")
	check("_", "", "", "Anna_Maria") // no LIKE wildcards
	check("%", "", "")
	// local day 2026-12-11 in CET = [2026-12-10 23:00, 2026-12-11 23:00) UTC
	check("", "2026-12-10 23:00:00", "2026-12-11 23:00:00", "Ben", "Anna_Maria")
	check("", "2026-12-11 00:00:00", "", "Anna_Maria")
	check("", "", "2026-12-11 00:00:00", "Ben")
}
