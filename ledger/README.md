# Ledger

Отдельный gRPC-сервер на `0.0.0.0:50051` (переменная `GRPC_PORT`), использующий прежние domain → repository → service. Точка входа `main.go` собирает зависимости, регистрирует LedgerService и health service, обрабатывает остановку процесса. Миграции не выполняются при запуске.

RPC: AddTransaction, ListTransactions, SetBudget, ListBudgets, GetReportSummary, BulkImport. Все получают контекст запроса. Валидация → InvalidArgument, превышение бюджета → FailedPrecondition, внутренние ошибки → Internal; отмена и дедлайн сохраняют соответствующие gRPC-коды.

Локальный запуск из корня: настройте DATABASE_URL и REDIS_ADDR для localhost, затем `go run ./ledger`. Compose передаёт DATABASE_URL на `db:5432` и REDIS_ADDR на `redis:6379`. PostgreSQL и Redis проверяются при старте. Кеш бюджетов — 20 с; отчёт вычисляется конкурентно без кеша.

Прежняя консольная демонстрация сохранена: из каталога ledger выполните `go run ./cmd/demo` (использует budgets.json).

Docker: `docker build -t cashapp-ledger:local ./ledger`. Проверка работающего контейнера: `docker compose exec ledger /app/ledger healthcheck`. Сервер не предоставляет HTTP и не требует публикации 50051 на хосте.

[Общий контракт](../proto/ledger/v1/ledger.proto), [миграции, .env, Makefile и проверки](../README.md).
