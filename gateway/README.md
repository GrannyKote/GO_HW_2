# Gateway

HTTP-API на `:8080`. Gateway получает интерфейс `ledger/service.Service` через фабрику `ledger/app.New(ctx)`. HTTP-запросы передают контекст в сервис и хранилище; отдельный процесс Ledger для работы API не требуется.

## Запуск

1. PostgreSQL + Redis, миграции Goose (см. [ledger/README.md](../ledger/README.md)).
2. Переменные окружения (те же, что у Ledger):

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
$env:REDIS_ADDR = "localhost:6379"
cd gateway
go run .
```

## Проверка cURL

Бюджет и транзакция:

```powershell
curl.exe -X POST http://localhost:8080/api/budgets -H "Content-Type: application/json" -d "{\"category\":\"food\",\"limit\":5000}"
curl.exe -X POST http://localhost:8080/api/transactions -H "Content-Type: application/json" -d "{\"amount\":450,\"category\":\"food\",\"description\":\"lunch\",\"date\":\"2025-09-10\"}"
curl.exe http://localhost:8080/api/transactions
curl.exe http://localhost:8080/api/budgets
```

Превышение бюджета — `409` и `{"error":"budget exceeded"}`.

Параллельный отчёт из PostgreSQL (без кеша):

```powershell
curl.exe "http://localhost:8080/api/reports/summary?from=2025-01-01&to=2025-12-31"
curl.exe "http://localhost:8080/api/reports/summary?from=2025-01-01&to=2025-12-31"
```

Перезапустите Gateway и снова выполните `GET /api/transactions` — данные должны остаться в PostgreSQL.

## Таймауты запросов

Все API-ручки имеют таймаут 2 секунды. Настройка перед запуском: `$env:REQUEST_TIMEOUT = "50ms"` (для обычной работы — `"2s"`). При отмене или превышении таймаута ответ: HTTP 504 и `{"error":"request canceled or timed out"}`. Некорректные даты отчёта, включая `from > to`, дают HTTP 400.

Пример ответа отчёта, описание heartbeat и воспроизводимые проверки: [корневой README](../README.md#сводный-отчёт).

## Пакетный импорт

`POST /api/transactions/bulk?workers=4` принимает массив DTO транзакций. Ответ HTTP 200 содержит `accepted`, `rejected`, `errors` с индексами от нуля и `unprocessed`. Допустимо 1–64 воркера, по умолчанию 4. Конвейер Ledger использует jobs/results, WaitGroup, атомарные счётчики и отдельный коллектор. При отмене — HTTP 504 с частичной сводкой; middleware ждёт её до 100 мс после отмены. Примеры запроса, ответа и проверок: [корневой README](../README.md#пакетный-импорт-транзакций).

## Docker Compose

Из корня репозитория: `docker compose up -d --wait db`, затем миграции Goose, `docker compose build gateway` и `docker compose up -d --wait gateway`. Redis запускается как зависимость. Внутренние адреса: `db:5432`, `redis:6379`. `curl.exe http://localhost:8080/ping` возвращает `pong`; healthcheck внутри контейнера использует `wget`.

Ручная сборка: `docker build --build-context ledger=./ledger -t cashapp-gateway:local ./gateway`. Дополнительный контекст нужен локальному модулю Ledger. Полные команды миграций, `docker run`, проверки всех эндпоинтов и сохранения данных: [корневой README](../README.md#запуск-в-docker-compose).
