// Package banking reads private GBP statement snapshots. Files owns storage,
// quota, export and removal. No bank credentials or payment operations.
package banking

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/files"
	"mu/internal/service"
	pb "mu/proto/service/banking/v1"
)

type Server struct{}

var Spec = service.Spec{Name: "banking", Page: "/banking", Icon: "banking.svg", Description: "Review imported bank statements", Scoped: true, Handler: new(Server), Endpoints: map[string]service.Endpoint{
	"Summary":      {Doc: "GBP inflows, outflows, dates and count from the latest private CSV import", AppPermission: "Read the latest imported statement’s date range, transaction count and totals only.", AppArgs: func(args map[string]any) bool { return len(args) == 0 }},
	"Accounts":     {Doc: "List private imported GBP statement snapshots, one ID per import"},
	"Balances":     {Doc: "Read the reported closing GBP balance for a statement ID, if supplied"},
	"Transactions": {Doc: "Read up to 12 GBP transactions by statement ID and offset, oldest first"},
	"Import":       {Writes: true, Doc: "Save a private GBP statement in Files. Supply a short name and CSV with date,description,amount and optional balance, oldest first"},
}}

func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("banking", "register: %v", err)
	}
}

const prefix = "Statement-"
const maxCSV = 512 << 10

var amount = regexp.MustCompile(`^-?[0-9]{1,12}(\.[0-9]{1,2})?$`)
var label = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 _-]{0,47}$`)

func parse(raw string) ([]*pb.Transaction, *pb.Balance, error) {
	if len(raw) > maxCSV || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return nil, nil, errors.New("use a UTF-8 CSV up to 512 KiB")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\ufeff")))
	header, err := r.Read()
	for i := range header {
		header[i] = strings.ToLower(strings.TrimSpace(header[i]))
	}
	h := strings.Join(header, ",")
	if err != nil || len(header) < 3 || len(header) > 4 || header[0] != "date" || header[1] != "description" || header[2] != "amount" || (h != "date,description,amount" && h != "date,description,amount,balance") {
		return nil, nil, errors.New("expected date,description,amount and optional balance")
	}
	var rows []*pb.Transaction
	b := &pb.Balance{Currency: "GBP"}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("invalid CSV record %d", len(rows)+2)
		}
		for i := range row {
			row[i] = strings.TrimSpace(row[i])
		}
		_, err = time.Parse(time.DateOnly, row[0])
		if err != nil || row[0] < b.Date || row[1] == "" || len(row[1]) > 200 || !amount.MatchString(row[2]) {
			return nil, nil, fmt.Errorf("check date order, description and amount at record %d", len(rows)+2)
		}
		b.Date = row[0]
		if len(row) == 4 {
			if !amount.MatchString(row[3]) {
				return nil, nil, fmt.Errorf("invalid balance at record %d", len(rows)+2)
			}
			b.Closing = row[3]
		}
		rows = append(rows, &pb.Transaction{Date: row[0], Description: row[1], Amount: row[2]})
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("no transactions")
	}
	return rows, b, nil
}
func owner(ctx context.Context) (string, error) {
	who := service.AccountFrom(ctx)
	if who == "" || service.RestrictedCaller(ctx) {
		return "", errors.New("sign in to Banking")
	}
	return who, nil
}
func statement(f *files.File, who string) bool {
	return f != nil && f.Owner == who && !f.Public && strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, ".csv") && f.Size <= maxCSV
}
func read(ctx context.Context, id string) ([]*pb.Transaction, *pb.Balance, error) {
	who, err := owner(ctx)
	if err != nil {
		return nil, nil, err
	}
	f, raw, err := files.Get(who, id)
	if err != nil || !statement(f, who) {
		return nil, nil, errors.New("statement not found")
	}
	return parse(string(raw))
}
func (Server) Import(ctx context.Context, q *pb.ImportRequest, out *pb.Account) error {
	who, err := owner(ctx)
	if err != nil {
		return err
	}
	if !label.MatchString(q.Name) {
		return errors.New("use a short label with letters, numbers, spaces or hyphens")
	}
	if _, _, err = parse(q.Csv); err != nil {
		return err
	}
	f, err := files.Put(who, prefix+q.Name+".csv", "text/csv", q.Csv, "")
	if err != nil {
		return err
	}
	out.Id = f.ID
	out.Name = f.Name
	return nil
}
func (Server) Accounts(ctx context.Context, _ *pb.AccountsRequest, out *pb.AccountsResponse) error {
	who, err := owner(ctx)
	if err != nil {
		return err
	}
	for _, f := range files.List(who) {
		if statement(f, who) {
			out.Accounts = append(out.Accounts, &pb.Account{Id: f.ID, Name: f.Name})
		}
	}
	return nil
}
func (Server) Balances(ctx context.Context, q *pb.StatementRequest, out *pb.Balance) error {
	_, b, err := read(ctx, q.Id)
	if err != nil {
		return err
	}
	if b.Closing == "" {
		return errors.New("statement has no reported balance")
	}
	out.Date = b.Date
	out.Closing = b.Closing
	out.Currency = b.Currency
	return nil
}
func (Server) Transactions(ctx context.Context, q *pb.StatementRequest, out *pb.TransactionsResponse) error {
	rows, _, err := read(ctx, q.Id)
	if err != nil {
		return err
	}
	start := int(q.Offset)
	if start < 0 || start > len(rows) {
		return errors.New("invalid offset")
	}
	end := min(start+12, len(rows))
	out.Transactions = rows[start:end]
	if end < len(rows) {
		out.NextOffset = int32(end)
	}
	return nil
}

// Summary never merges overlapping imports or exposes merchant descriptions.
func (s Server) Summary(ctx context.Context, _ *pb.AccountsRequest, out *pb.SummaryResponse) error {
	var list pb.AccountsResponse
	if err := s.Accounts(ctx, nil, &list); err != nil {
		return err
	}
	if len(list.Accounts) == 0 {
		return errors.New("import a GBP statement in Banking first")
	}
	rows, _, err := read(ctx, list.Accounts[0].Id)
	if err != nil {
		return err
	}
	summarize(rows, out)
	return nil
}
func summarize(rows []*pb.Transaction, out *pb.SummaryResponse) {
	var spent, received int64
	for _, t := range rows {
		whole, frac, _ := strings.Cut(strings.TrimPrefix(t.Amount, "-"), ".")
		// parse enforces at most 12 whole digits and two fractional digits.
		pennies, _ := strconv.ParseInt(whole+(frac + "00")[:2], 10, 64)
		if strings.HasPrefix(t.Amount, "-") {
			spent += pennies
		} else {
			received += pennies
		}
	}
	pounds := func(n int64) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }
	out.Spent = pounds(spent)
	out.Received = pounds(received)
	out.Currency = "GBP"
	out.Count = int32(len(rows))
	out.Start = rows[0].Date
	out.End = rows[len(rows)-1].Date
}
