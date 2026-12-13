package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"ledger/app"
	ledger "ledger/service"
)

func main() {
	ctx := context.Background()
	svc, closeFn, err := app.New(ctx)
	if err != nil {
		log.Fatalf("init ledger: %v", err)
	}
	defer closeFn()

	fmt.Println("Ledger service started")

	f, err := os.Open("budgets.json")
	if err != nil {
		log.Fatalf("open budgets.json: %v", err)
	}
	defer f.Close()

	if err := svc.LoadBudgets(ctx, bufio.NewReader(f)); err != nil {
		log.Fatalf("load budgets: %v", err)
	}
	fmt.Println("Budgets loaded from budgets.json")

	if err := svc.SetBudget(ctx, ledger.Budget{Category: "transport", Limit: 2500}); err != nil {
		log.Fatalf("set budget: %v", err)
	}
	fmt.Println("SetBudget: transport limit updated to 2500")

	tryAdd := func(label string, tx ledger.Transaction) {
		if _, err := svc.AddTransaction(ctx, tx); err != nil {
			fmt.Printf("%s: rejected — %v\n", label, err)
			return
		}
		fmt.Printf("%s: ok\n", label)
	}

	tryAdd("Food within budget", ledger.Transaction{
		Amount: 1500.50, Category: "food", Description: "Groceries", Date: "2026-10-01",
	})
	tryAdd("Transport within budget", ledger.Transaction{
		Amount: 320, Category: "transport", Description: "Taxi", Date: "2026-10-03",
	})
	tryAdd("Food over budget", ledger.Transaction{
		Amount: 4000, Category: "food", Description: "Would exceed food limit", Date: "2026-10-06",
	})
	tryAdd("Uncategorized (no budget)", ledger.Transaction{
		Amount: 500, Category: "gifts", Description: "No budget set", Date: "2026-10-07",
	})

	fmt.Println("Transactions:")
	txs, err := svc.ListTransactions(ctx)
	if err != nil {
		log.Fatalf("list transactions: %v", err)
	}
	for _, tx := range txs {
		fmt.Println(tx)
	}
}
