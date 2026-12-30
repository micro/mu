package banking

import (
	"context"
	"mu/internal/files"
	"mu/internal/service"
	pb "mu/proto/service/banking/v1"
	"testing"
)

func TestStatement(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const who = "banking-test"
	defer files.DeleteAll(who)
	ctx := service.WithAccount(context.Background(), who)
	svc := Server{}
	var a pb.Account
	q := &pb.ImportRequest{Name: "December", Csv: "date,description,amount,balance\n2026-12-01,\"Train, bus\",-4.50,123.45\n"}
	if err := svc.Import(ctx, q, &a); err != nil {
		t.Fatal(err)
	}
	var out pb.TransactionsResponse
	req := &pb.StatementRequest{Id: a.Id}
	if err := svc.Transactions(ctx, req, &out); err != nil || len(out.Transactions) != 1 || out.Transactions[0].Amount != "-4.50" {
		t.Fatal(&out, err)
	}
	var totals pb.SummaryResponse
	if err := svc.Summary(ctx, nil, &totals); err != nil || totals.Spent != "4.50" || totals.Received != "0.00" {
		t.Fatal(&totals, err)
	}
	var b pb.Balance
	if err := svc.Balances(ctx, req, &b); err != nil || b.Closing != "123.45" {
		t.Fatal(&b, err)
	}
	for _, other := range []context.Context{context.Background(), service.WithAccount(context.Background(), "other"), service.WithRestrictedCaller(ctx)} {
		if svc.Transactions(other, req, &pb.TransactionsResponse{}) == nil {
			t.Fatal("foreign statement")
		}
	}
	if err := files.Delete(who, a.Id); err != nil || svc.Balances(ctx, req, &b) == nil {
		t.Fatal("deleted statement readable", err)
	}
}
func TestInvalidCSV(t *testing.T) {
	for _, raw := range []string{"", "date,description,amount", "date,description,amount\n2026-01-01,test,1.001", "date,description,amount\n2026-02-30,test,1", "date,description,amount\n2026-02-02,test,1\n2026-01-01,test,1"} {
		if _, _, err := parse(raw); err == nil {
			t.Fatal(raw)
		}
	}
}
