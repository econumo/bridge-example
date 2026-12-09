package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestListTransactions_Deterministic(t *testing.T) {
	from := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 1, 0)
	for _, id := range []string{"checking", "savings"} {
		a, err := ListTransactions(context.Background(), id, from, to)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := ListTransactions(context.Background(), id, from, to)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s: two calls differ", id)
		}
	}
}

func TestListTransactions_IDsUniqueAndStable(t *testing.T) {
	from := time.Date(2025, 6, 3, 9, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 400)
	subFrom := from.AddDate(0, 2, 0).Add(5 * time.Hour)
	subTo := subFrom.AddDate(0, 1, 0)
	for _, id := range []string{"checking", "savings"} {
		all, err := ListTransactions(context.Background(), id, from, to)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		var inSub []Transaction
		for _, tx := range all {
			if seen[tx.ID] {
				t.Fatalf("%s: duplicate id %s", id, tx.ID)
			}
			seen[tx.ID] = true
			if !tx.Posted.Before(subFrom) && tx.Posted.Before(subTo) {
				inSub = append(inSub, tx)
			}
		}
		sub, _ := ListTransactions(context.Background(), id, subFrom, subTo)
		if !reflect.DeepEqual(sub, inSub) {
			t.Fatalf("%s: sub-range rows differ:\n%v\n%v", id, sub, inSub)
		}
	}
}

func TestListTransactions_RowsAreInsideTheBounds(t *testing.T) {
	from := time.Date(2026, 4, 30, 17, 13, 0, 0, time.UTC)
	to := time.Date(2026, 6, 1, 11, 59, 59, 0, time.UTC)
	for _, id := range []string{"checking", "savings"} {
		rows, err := ListTransactions(context.Background(), id, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			t.Fatalf("%s: no rows", id)
		}
		for _, tx := range rows {
			if tx.Posted.Before(from) || !tx.Posted.Before(to) {
				t.Fatalf("%s: %s posted %v outside [%v, %v)", id, tx.ID, tx.Posted, from, to)
			}
		}
	}
}

func TestListAccounts_IDsAreClean(t *testing.T) {
	accounts, err := ListAccounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, a := range accounts {
		if a.ID != strings.TrimSpace(a.ID) || strings.Contains(a.ID, "  ") || a.ID == "" {
			t.Fatalf("unclean id %q", a.ID)
		}
		key := strings.ToLower(a.ID)
		if seen[key] {
			t.Fatalf("duplicate id %q", a.ID)
		}
		seen[key] = true
	}
}
