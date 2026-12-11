# GO_HW_2

**Gateway** — HTTP-API для клиентов. **Ledger** — доменная логика, PostgreSQL и Redis. Gateway импортирует пакет `ledger/service` (интерфейс сервиса) и `ledger/app` (фабрика): те же эндпоинты, что в ДЗ 5, но данные хранятся в БД и переживают перезапуск; сводные отчёты кешируются в Redis.

Подробнее: [gateway/README.md](gateway/README.md), [ledger/README.md](ledger/README.md).

## Требования

- Go 1.27.1
- PostgreSQL, Redis
- [Goose](https://github.com/pressly/goose) для миграций

## Быстрый старт

```powershell
docker compose up -d
go install github.com/pressly/goose/v3/cmd/goose@latest

$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
$env:REDIS_ADDR = "localhost:6379"

cd ledger
goose -dir ./migrations postgres $env:DATABASE_URL up
go run .
```

В другом терминале:

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
$env:REDIS_ADDR = "localhost:6379"
cd gateway
go run .
```

### Миграции

```powershell
goose -dir ./ledger/migrations postgres $env:DATABASE_URL up
goose -dir ./ledger/migrations postgres $env:DATABASE_URL down
```

Таблицы: `budgets` (категория, лимит), `expenses` (транзакции).

### Переменные окружения

- **PostgreSQL:** `DATABASE_URL` или `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASS`, `DB_NAME` (по умолчанию `localhost:5432`, `postgres`/`postgres`, БД `cashapp`, `sslmode=disable`).
- **Redis:** `REDIS_ADDR` (`localhost:6379`), `REDIS_DB` (`0`), `REDIS_PASSWORD` (опционально).

## Gateway — эндпоинты

| Метод | Путь | Описание |
|-------|------|----------|
| `POST` | `/api/transactions` | Создать транзакцию → таблица `expenses` |
| `GET` | `/api/transactions` | Список из БД |
| `POST` | `/api/budgets` | UPSERT бюджета → таблица `budgets` |
| `GET` | `/api/budgets` | Список (кеш Redis ~20 с) |
| `GET` | `/api/reports/summary?from=&to=` | Отчёт по категориям (кеш Redis 30 с) |

Примеры:

```powershell
curl.exe -X POST http://localhost:8080/api/budgets -H "Content-Type: application/json" -d "{\"category\":\"food\",\"limit\":5000}"
curl.exe -X POST http://localhost:8080/api/transactions -H "Content-Type: application/json" -d "{\"amount\":450,\"category\":\"food\",\"description\":\"lunch\",\"date\":\"2025-09-10\"}"
curl.exe http://localhost:8080/api/transactions
curl.exe "http://localhost:8080/api/reports/summary?from=2025-01-01&to=2025-12-31"
```

Второй подряд `GET /api/reports/summary` с теми же датами обслуживается из Redis (cache hit). После перезапуска Gateway данные остаются в PostgreSQL.

## Тесты

Нужны PostgreSQL и Redis (те же `DATABASE_URL` / `REDIS_ADDR`). Интеграционные тесты пропускаются, если БД недоступна.

```powershell
go test ./ledger/... ./gateway/... -cover -coverprofile=cover.out
go tool cover -func=cover.out
go tool cover -html=cover.out -o cover.html
```

Unit-тесты валидации, бизнес-правил и HTTP-ошибок не требуют БД. Интеграционные тесты пропускаются при недоступности PostgreSQL или Redis. Они очищают таблицы и кеш: используйте отдельную тестовую БД и отдельный `REDIS_DB`.

## Ledger (демо)

```powershell
cd ledger
go run .
```

Загружает `budgets.json`, демонстрирует добавление транзакций с проверкой лимитов в PostgreSQL.

## Структура слоёв

- `ledger/internal/domain` — сущности, валидация и контракты репозиториев бюджетов, расходов и отчётов. Не зависит от HTTP и хранения.
- `ledger/internal/repository/pg` — реализации контрактов: SQL PostgreSQL и кеш Redis.
- `ledger/internal/service` — проверка лимита бюджета, валидации, загрузка бюджетов из JSON. Получает доменные интерфейсы через конструктор, не зависит от конкретного хранилища.
- `ledger/internal/app` — конфигурация из окружения, открытие подключений и сборка сервиса. PostgreSQL проверяется через `PingContext(ctx)`. При ошибке открытые ресурсы закрываются; миграции выполняются отдельно через Goose.
- `ledger/service`, `ledger/app` — публичный интерфейс приложения и фабрика для Gateway, который находится в другом Go-модуле и не может импортировать `ledger/internal`.
- `gateway/internal/api` — HTTP-обработчики с внедрённым сервисом; прежние DTO, маршруты и формат ошибок сохранены.
- `ledger/testutil` — вспомогательная сборка сервиса и очистка хранилища только для интеграционных тестов.

Gateway получает готовый сервис один раз при запуске:

```go
svc, closeFn, err := app.New(ctx)
if err != nil {
    log.Fatalf("init ledger storage: %v", err)
}
defer closeFn()
h := api.NewHandler(svc)
```

Фабрика возвращает `(service.Service, func(), error)`. Каждый вызов создаёт собственные подключения, глобального состояния хранилища нет. Gateway не импортирует SQL, драйвер БД или репозитории. Ошибки валидации дают HTTP 400, превышение бюджета — 409, ошибки хранения — 500 без внутренних деталей. Категории без установленного бюджета остаются без ограничения.

Проверка суммы и вставка сериализованы внутри одного экземпляра сервиса. Для нескольких одновременно работающих экземпляров потребуется координация на уровне PostgreSQL.

## Проверка перед сдачей

Из корня репозитория:

```powershell
go test ./ledger/... ./gateway/...
go vet ./ledger/... ./gateway/...
```

Для полной проверки поднимите PostgreSQL и Redis, примените миграции и повторите тесты и cURL-сценарии выше. Для проверки границы лимита установите бюджет 500, добавьте расход 400, затем расход 200: второй запрос должен вернуть `409` и `{"error":"budget exceeded"}`, а список расходов должен содержать только первую запись.
