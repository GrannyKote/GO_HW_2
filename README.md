# GO_HW_2 — Gateway + Ledger по gRPC

[Репозиторий](https://github.com/GrannyKote/GO_HW_2).

Gateway принимает HTTP-запросы и вызывает отдельный процесс Ledger по gRPC. Ledger содержит домен, сервис с проверкой бюджета, PostgreSQL-репозитории, конкурентные отчёты и пул пакетного импорта. Gateway не импортирует Go-модуль Ledger и не подключается к PostgreSQL или Redis.

## Структура

- `proto/ledger/v1/ledger.proto` — общий контракт: транзакции, бюджеты, отчёт и BulkImport.
- `ledger/ledger/v1`, `gateway/ledger/v1` — локальные сгенерированные пакеты каждого модуля; отдельного Go-модуля для proto нет.
- `ledger/internal/domain`, `repository/pg`, `service` — прежние сущности, хранение и бизнес-правила.
- `ledger/internal/app` — создание PostgreSQL/Redis и сборка сервиса; миграции не запускает.
- `ledger/internal/grpcserver` — адаптер сервиса к gRPC, преобразование ошибок в статусы.
- `ledger/main.go` — gRPC-сервер `0.0.0.0:50051`, health service, корректная остановка.
- `ledger/cmd/demo` — прежняя консольная демонстрация, запускается из `ledger` командой `go run ./cmd/demo`.
- `gateway/internal/ledgerclient` — gRPC-клиент, локальные транспортные модели и преобразование статусов.
- `gateway/internal/api` — прежние HTTP DTO, эндпоинты и middleware таймаута.

## Требования

Go 1.27.1+, Docker Engine с Linux containers и Docker Compose v2, GNU Make, Goose. Для изменения proto нужны protoc и два генератора. Генерированные `.pb.go` уже включены в Git, поэтому обычная сборка не требует protoc.

```sh
go install github.com/pressly/goose/v3/cmd/goose@latest
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
```

Добавьте каталог `go env GOPATH` / `bin` в PATH (или используйте свой GOBIN). В рабочей проверке использовались protoc 37.0, protoc-gen-go 1.36.12, protoc-gen-go-grpc 1.6.2 и Goose 3.30.2. Установка protoc и генераторов описана также в [официальном gRPC Quick start](https://grpc.io/docs/languages/go/quickstart/).

## Запуск Compose

Команды выполняются из корня:

```sh
cp .env.example .env
# заполнить значения .env
docker compose up -d --wait db
make migrate-up
make compose-up
make logs
```

Порядок существенен: сначала healthy PostgreSQL, затем ручные миграции Goose, затем приложения. `make compose-up` собирает образы и запускает db + redis + ledger + gateway; отдельного migration-сервиса нет. Redis сохраняется как зависимость Ledger для кеша бюджетов. Gateway ожидает healthy Ledger, Ledger — healthy db и Redis.

Пошаговая альтернатива:

```sh
docker compose up -d --wait db
make migrate-up
docker compose up -d --build --wait ledger
# в логе Ledger: gRPC listening on 0.0.0.0:50051
docker compose up -d --build --wait gateway
# в логе Gateway: connected to Ledger at ledger:50051
docker compose ps
```

```sh
curl http://localhost:8080/ping
docker compose exec gateway wget -qO- http://localhost:8080/ping
docker compose exec ledger /app/ledger healthcheck
```

`/ping` возвращает ровно `pong`, проверяет HTTP-процесс и не вызывает бизнес-логику. Для Ledger используется стандартный gRPC health service. Порт 50051 доступен только в сети Compose, наружу не публикуется. Ledger не имеет HTTP-сервера; Gateway не имеет настроек БД.

`make compose-down` останавливает стенд с сохранением тома PostgreSQL. Данные хранятся в `pgdata18`, смонтированном в `/var/lib/postgresql` для PostgreSQL 18. Старый том PostgreSQL 16 `pgdata` не удаляется и не переиспользуется; его данные переносятся отдельно через dump/restore.

### Переменные окружения

Make читает `.env` и экспортирует значения своим командам; Compose также читает `.env`. Можно передать значение прямо Make: `make migrate-up DATABASE_URL='postgres://...'`.

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | postgres / postgres / cashapp | Настройки контейнера БД |
| `DB_PORT` | 5432 | Порт БД на хосте |
| `DATABASE_URL` | задаётся в `.env` | URL для Goose с хоста: localhost:5432/cashapp |
| `LEDGER_DATABASE_URL` | postgres://postgres:postgres@db:5432/cashapp?sslmode=disable | URL БД внутри Compose, передаётся Ledger как DATABASE_URL |
| `REDIS_PORT` | 6379 | Порт Redis на хосте |
| `REDIS_ADDR` | redis:6379 в Compose | Адрес кеша для Ledger; локально localhost:6379 |
| `GRPC_PORT` | 50051 | Порт прослушивания Ledger |
| `LEDGER_ADDR` | ledger:50051 в Compose, localhost:50051 без env | Адрес Ledger для Gateway |
| `LEDGER_CONNECT_TIMEOUT` | 5s | Ожидание готовности gRPC-транспорта при старте Gateway |
| `HTTP_PORT` | 8080 | Порт HTTP на хосте; внутри контейнера Gateway — 8080 |
| `REQUEST_TIMEOUT` | 2s | Таймаут HTTP-запроса, передаётся в gRPC и SQL |

Если локальный PostgreSQL занимает 5432, измените в `.env` `DB_PORT=5433` и порт в `DATABASE_URL`. Адрес `db:5432` в `LEDGER_DATABASE_URL` остаётся прежним. При изменении пользователя/пароля/имени БД согласованно обновите оба URL. При изменении `GRPC_PORT` обновите порт в `LEDGER_ADDR`.

### Сборка без Compose

```sh
make build
docker build -t cashapp-ledger:local ./ledger
docker build -t cashapp-gateway:local ./gateway
```

Dockerfile обоих сервисов: builder на `golang:1.27-alpine`, `CGO_ENABLED=0`, `-ldflags="-s -w"`; runner на `alpine:3.24` с непривилегированным пользователем. Gateway больше не требует дополнительного build context Ledger: это независимые Go-модули.

Для локального запуска запустите PostgreSQL и Redis, примените миграции, затем в отдельных терминалах задайте окружение и запустите процессы. Пример PowerShell:

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
$env:REDIS_ADDR = "localhost:6379"
go run ./ledger
```

```powershell
$env:LEDGER_ADDR = "localhost:50051"
$env:HTTP_PORT = "8080"
$env:REQUEST_TIMEOUT = "2s"
go run ./gateway
```

Обычный `go run` сам файл `.env` не загружает. При ошибке подключения Gateway логирует ошибку и завершает запуск. Ledger проверяет БД и Redis при старте; SQL-миграции остаются отдельным шагом.

## HTTP API и проверки

HTTP-контракты сохранены:

| Метод | Путь | Результат |
|---|---|---|
| GET | `/ping` | 200, pong |
| POST | `/api/budgets` | 201, бюджет |
| GET | `/api/budgets` | 200, массив бюджетов |
| POST | `/api/transactions` | 201, транзакция |
| GET | `/api/transactions` | 200, массив транзакций |
| GET | `/api/reports/summary?from=...&to=...` | 200, сводка |
| POST | `/api/transactions/bulk?workers=4` | 200, сводка импорта |

Пример cURL для PowerShell на чистой БД:

```powershell
'{"category":"food","limit":500}' | curl.exe -i -H "Content-Type: application/json" --data-binary '@-' http://localhost:8080/api/budgets
curl.exe http://localhost:8080/api/budgets
'{"amount":450,"category":"food","description":"lunch","date":"2026-01-10"}' | curl.exe -i -H "Content-Type: application/json" --data-binary '@-' http://localhost:8080/api/transactions
curl.exe http://localhost:8080/api/transactions
curl.exe "http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31"
```

Сводка использует обе границы периода включительно. Неизвестные/невозможные даты и `from > to` дают 400. Ledger получает DISTINCT категорий и считает суммы по категориям параллельно, используя WaitGroup и отдельные слоты результатов. Heartbeat раз в 400 мс пишет о расчёте; при завершении/отмене останавливается и завершается до возврата метода. Кеш отчёта не используется.

Пример HTTP-ответа отчёта (gRPC внутри передаёт `map<string,double> totals`; Gateway восстанавливает прежний HTTP DTO):

```json
{"from":"2026-01-01","to":"2026-01-31","categories":[{"category":"food","total":450}],"grand_total":450}
```

### Пакетный импорт

```powershell
'[{"amount":10,"category":"food","date":"2026-01-11"},{"amount":0,"category":"food","date":"2026-01-11"}]' | curl.exe -i -H "Content-Type: application/json" --data-binary '@-' "http://localhost:8080/api/transactions/bulk?workers=4"
```

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"transaction amount must be positive"}],"unprocessed":0}
```

`workers`: по умолчанию 4, допустимо 1–64. Неверный или повторный параметр, null/объект вместо массива и лишний JSON дают 400; пустой массив — нулевую сводку. Индексы от нуля, ошибки отсортированы по индексу. Даже при частичных отказах результат — HTTP 200.

Gateway отправляет весь массив одним RPC `BulkImport`, поэтому конвейер jobs → workers → results → collector, WaitGroup и атомарные счётчики работают именно в Ledger. Проверка бюджета и запись одной категории сериализованы внутри экземпляра сервиса; несколько процессов Ledger потребуют координации через PostgreSQL. Принятые элементы сохраняются отдельно, общей транзакции и отката массива нет. При конкуренции порядок принятых элементов может отличаться от входного.

### Ошибки и таймауты

| Событие / gRPC-статус | HTTP |
|---|---|
| Невалидные данные / InvalidArgument | 400 |
| Превышение бюджета / FailedPrecondition, Aborted | 409 |
| DeadlineExceeded, Canceled | 504 |
| Internal, Unavailable и прочие ошибки | 500 |

Ошибки имеют вид `{"error":"..."}`. Внутренние ошибки БД/транспорта не раскрываются в общих HTTP-ошибках. Таймаут и отмена: `{"error":"request canceled or timed out"}`. Middleware создаёт контекст с `REQUEST_TIMEOUT` и передаёт его в каждый RPC; Ledger передаёт его сервису и QueryContext/QueryRowContext/ExecContext. При разрыве HTTP-запроса отмена также передаётся по gRPC.

При отмене BulkImport сервис формирует частичную сводку: accepted — сохранённые операции, rejected — начатые операции с ошибкой, unprocessed — ещё не начатые. Сервер прикладывает её к gRPC status details, если может отправить ответ. Если details дошли, HTTP 504 дополнительно содержит эти поля. При локальном дедлайне gRPC-клиент может завершить RPC раньше получения details: тогда Gateway возвращает только JSON с ошибкой, не выдумывая нулевую сводку. Отменённый импорт не следует считать атомарным.

Middleware даёт обработчику до 100 мс после отмены на завершение и формирование ошибки, затем возвращает обычный 504. Частичный успешный HTTP-ответ не отправляется.

## Proto и Makefile

`make proto` выполняет обе команды:

```sh
protoc -I ./proto --go_out=./ledger --go_opt=paths=source_relative --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative proto/ledger/v1/ledger.proto
protoc -I ./proto --go_out=./gateway --go_opt=paths=source_relative --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative proto/ledger/v1/ledger.proto
```

Генераторы и protoc должны быть в PATH. Параметры можно переопределить через `PROTOC`, `PROTOC_FLAGS`. `proto/google/protobuf/empty.proto` взят без изменений из официального protoc 37.0 с сохранением лицензии, чтобы генерация не зависела от системного include-пути.

| Цель | Действие |
|---|---|
| make build | Gateway и Ledger в bin/ |
| make test | Все Go-пакеты обоих модулей, последовательно |
| make test-race | Те же тесты под race detector, CGO_ENABLED=1 |
| make migrate-up / migrate-down | Goose с DATABASE_URL из .env/окружения |
| make compose-up / compose-down | Сборка/запуск и остановка Compose |
| make logs | Поток логов gateway, ledger и db |
| make proto | Обновление двух локальных protobuf-пакетов |

## Тесты

```sh
make build
make test
go vet ./ledger/... ./gateway/...
```

Gateway-тесты запускают реальный локальный gRPC-транспорт с тестовым сервером, не импортируя код Ledger. Тесты Ledger проверяют бизнес-правила, worker pool, статусы и передачу отмены через настоящий gRPC. SQL-интеграционные тесты требуют **отдельной мигрированной тестовой БД**, очищают таблицы и запускаются последовательно.

Пример PowerShell:

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable"
make migrate-up
$env:LEDGER_TEST_POSTGRES_ONLY = "1"
make build
make test
```

В этом режиме `TestGatewayProcessThroughGRPCToPostgres` поднимает gRPC-сервер с настоящим PostgreSQL и запускает Gateway отдельным процессом. Проверяет бюджеты, транзакции, отчёт, bulk, HTTP 400/409/504/500; таймаут проверяется блокировкой SQL-таблицы. Test-only фабрика обходит Redis, продуктивная фабрика и Compose продолжают подключать его. Если бинарь находится не в bin/, задайте `GATEWAY_BINARY` абсолютным путём.

Для race detector нужен C-компилятор. При использовании переносного Zig на Windows: `CGO_ENABLED=1`, `CC` = `zig.exe cc -target x86_64-windows-gnu`, `CGO_LDFLAGS=-lapi-ms-win-core-synch-l1-2-0`, затем `go test -race -ldflags=-linkmode=external -p 1 ./ledger/... ./gateway/...`.

Сборку образов и запуск всего Compose нужно проверять при рабочем Docker Engine. Если хранилище Docker сообщает read-only file system или на системном диске нет места, сначала требуется восстановить Docker; проверка `docker compose config --quiet` подтверждает только структуру конфигурации, а не запуск контейнеров.
