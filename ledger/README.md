# Ledger

Бизнес-логика, PostgreSQL и Redis-кеш. Gateway импортирует пакет `ledger/service` (интерфейс сервиса) и `ledger/app` (фабрика) и вызывает методы сервиса с контекстом.

## PostgreSQL и миграции (Goose)

1. Поднимите PostgreSQL (локально или через Docker из корня репозитория):

```powershell
docker compose up -d --wait db redis
```

2. Создайте БД `cashapp` (в `docker-compose.yml` она создаётся автоматически).

3. Установите Goose:

```powershell
go install github.com/pressly/goose/v3/cmd/goose@latest
```

4. Задайте строку подключения и примените миграции:

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
goose -dir ./migrations postgres $env:DATABASE_URL up
```

Откат:

```powershell
goose -dir ./migrations postgres $env:DATABASE_URL down
```

Миграции лежат в `ledger/migrations/` (таблицы `budgets`, `expenses`).

## Переменные окружения

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `DATABASE_URL` | — | Полный DSN PostgreSQL (приоритет) |
| `DB_HOST` | `localhost` | Хост БД |
| `DB_PORT` | `5432` | Порт |
| `DB_USER` | `postgres` | Пользователь |
| `DB_PASS` | `postgres` | Пароль |
| `DB_NAME` | `cashapp` | Имя БД |
| `REDIS_ADDR` | `localhost:6379` | Redis |
| `REDIS_DB` | `0` | Номер БД Redis |
| `REDIS_PASSWORD` | — | Пароль Redis (опционально) |

## Запуск

После `goose up`:

```powershell
cd ledger
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
$env:REDIS_ADDR = "localhost:6379"
go run .
```

Фабрика проверяет подключения к PostgreSQL и Redis при запуске. Данные транзакций и бюджетов сохраняются в БД и переживают перезапуск.

## Кеш

- `ListBudgets(ctx)` — ключ `budgets:all`, TTL ~20 с; после `SetBudget(ctx, budget)` ключ удаляется.
- `GetReportSummary(ctx, from, to)` — параллельный расчёт без кеша: категории через DISTINCT, отдельная горутина на категорию, сбор после WaitGroup. Все SQL-запросы учитывают контекст. Heartbeat с тикером 400 мс прекращается при завершении или отмене.

Подробности и проверки: [корневой README](../README.md#сводный-отчёт).

## Пакетный импорт

`POST /api/transactions/bulk?workers=4` принимает массив DTO транзакций. Ответ HTTP 200 содержит `accepted`, `rejected`, `errors` с индексами от нуля и `unprocessed`. Допустимо 1–64 воркера, по умолчанию 4. Конвейер Ledger использует jobs/results, WaitGroup, атомарные счётчики и отдельный коллектор. При отмене — HTTP 504 с частичной сводкой; middleware ждёт её до 100 мс после отмены. Примеры запроса, ответа и проверок: [корневой README](../README.md#пакетный-импорт-транзакций).

## Docker-образ

Из корня: `docker build -t cashapp-ledger:local ./ledger`. Multi-stage Dockerfile собирает статический бинарь, переносит его и `budgets.json` в Alpine и запускает демонстрацию от непривилегированного пользователя. Ledger не включён в Compose, Gateway использует его как библиотеку. Порядок ручных миграций и запуска: [корневой README](../README.md#запуск-в-docker-compose).
