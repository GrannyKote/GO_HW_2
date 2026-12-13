# GO_HW_2

**Gateway** — HTTP-API для клиентов. **Ledger** — доменная логика, PostgreSQL и Redis. Gateway импортирует пакет `ledger/service` (интерфейс сервиса) и `ledger/app` (фабрика): те же эндпоинты, что в ДЗ 5, но данные хранятся в БД и переживают перезапуск; бюджеты кешируются в Redis, а отчёты рассчитываются параллельно с поддержкой отмены.

Подробнее: [gateway/README.md](gateway/README.md), [ledger/README.md](ledger/README.md).

## Требования

- Go 1.27.1
- PostgreSQL, Redis
- [Goose](https://github.com/pressly/goose) для миграций

## Запуск в Docker Compose

Нужны работающий Docker Engine в режиме Linux containers, Docker BuildKit и Docker Compose v2 с поддержкой `additional_contexts`. Команды выполняются из корня репозитория. В Compose запускаются только `db`, `redis`, `gateway`. Ledger остаётся библиотекой внутри Gateway; отдельный образ Ledger собирается для будущих заданий.

1. Запустите PostgreSQL и дождитесь healthy:

```powershell
docker compose up -d --wait db
docker compose ps db
```

Compose использует PostgreSQL 18, пользователя/пароль `postgres`/`postgres` и БД **cashapp**. Порт хоста по умолчанию 5432. Если его уже занимает локальный PostgreSQL, перед запуском задайте `$env:DB_PORT = "5433"`; при миграции используйте тот же порт. В сети Compose адрес БД всегда `db:5432`.

2. Примените миграции вручную с хоста:

```powershell
go install github.com/pressly/goose/v3/cmd/goose@latest
$dbPort = if ($env:DB_PORT) { $env:DB_PORT } else { "5432" }
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:${dbPort}/cashapp?sslmode=disable"
goose -dir ./ledger/migrations postgres $env:DATABASE_URL up
```

Если Goose установлен не в PATH, используйте полный путь к бинарю из `go env GOPATH` / `bin`. Миграции не запускаются ни фабрикой Ledger, ни контейнером, ни отдельным Compose-сервисом.

3. Соберите и запустите Gateway:

```powershell
docker compose build gateway
docker compose up -d --wait gateway
docker compose ps
```

`depends_on` ожидает healthy у `db` и `redis`. Внутри Gateway задан `DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable` и `REDIS_ADDR=redis:6379`. Redis сохраняет существующее кеширование бюджетов; без него текущая фабрика не запускается. Host-порт Redis настраивается `REDIS_PORT`, по умолчанию 6379. Таймаут API настраивается `REQUEST_TIMEOUT`, по умолчанию 2s.

4. Проверьте с хоста и внутри контейнера:

```powershell
curl.exe --fail http://localhost:8080/ping
docker compose exec gateway wget -qO- http://localhost:8080/ping
```

Оба запроса возвращают ровно `pong`. Healthcheck Gateway использует тот же `wget`; `docker compose ps` показывает healthy. `/ping` проверяет HTTP-процесс и не обращается к Ledger или БД. Проверки PostgreSQL и Redis имеют собственные healthcheck.

5. Проверьте данные API на чистой БД:

```powershell
'{"category":"food","limit":5000}' | curl.exe --fail -H "Content-Type: application/json" --data-binary '@-' http://localhost:8080/api/budgets
curl.exe --fail http://localhost:8080/api/budgets
'{"amount":450,"category":"food","description":"lunch","date":"2026-01-10"}' | curl.exe --fail -H "Content-Type: application/json" --data-binary '@-' http://localhost:8080/api/transactions
curl.exe --fail http://localhost:8080/api/transactions
curl.exe --fail "http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31"
'[{"amount":10,"category":"food","date":"2026-01-11"},{"amount":0,"category":"food","date":"2026-01-11"}]' | curl.exe --fail -H "Content-Type: application/json" --data-binary '@-' "http://localhost:8080/api/transactions/bulk?workers=4"
```

Бюджет и одиночная транзакция возвращают HTTP 201; списки и отчёт — 200, отчёт содержит сумму 450. Пакетный импорт возвращает 200, `accepted: 1`, `rejected: 1`, ошибка имеет индекс 1. После импорта сумма отчёта станет 460. При повторном запуске сценария уже сохранённые расходы учитываются заново.

Остановка с сохранением данных: `docker compose down`. Данные PostgreSQL хранятся в именованном томе `pgdata18`. Для PostgreSQL 18 монтируется `/var/lib/postgresql`, согласно [инструкции официального образа](https://hub.docker.com/_/postgres). Старый том `pgdata` от PostgreSQL 16 не удаляется и не переиспользуется: для переноса старых данных нужен отдельный dump/restore.

### Сборка Dockerfile вручную

Оба Dockerfile имеют два этапа: официальный `golang:1.27-alpine` скачивает модули и собирает статический бинарь с `CGO_ENABLED=0` и `-ldflags="-s -w"`; лёгкий `alpine:3.24` содержит бинарь, CA-сертификаты и запускает приложение от непривилегированного пользователя. Версия Go соответствует требованию `go 1.27.1` модулей; пример Go 1.24 для этих зависимостей недостаточен.

```powershell
docker build --build-context ledger=./ledger -t cashapp-gateway:local ./gateway
docker build -t cashapp-ledger:local ./ledger
```

Контекст Gateway остаётся `./gateway`. Дополнительный локальный контекст `ledger=./ledger` нужен для `replace ledger => ../ledger`, сохраняющего библиотечное подключение. Compose передаёт его через [additional_contexts](https://docs.docker.com/reference/compose-file/build/#additional_contexts). Без этого параметра отдельная сборка Gateway не увидит исходники Ledger. `.dockerignore` исключает тесты, локальные env-файлы и бинарные артефакты из обоих контекстов.

Для проверки `docker run` после запуска и миграций БД из Compose сначала остановите Compose Gateway, чтобы освободить 8080:

```powershell
docker compose stop gateway
$dbId = docker compose ps -q db
$network = docker inspect --format '{{range $name, $value := .NetworkSettings.Networks}}{{$name}}{{end}}' $dbId
docker run -d --name cashapp-gateway-manual --network $network -p 8080:8080 -e "DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable" -e "REDIS_ADDR=redis:6379" cashapp-gateway:local
curl.exe --fail http://localhost:8080/ping
docker exec cashapp-gateway-manual wget -qO- http://localhost:8080/ping
docker stop cashapp-gateway-manual
docker rm cashapp-gateway-manual
docker compose up -d --wait gateway
```

Перед `docker run` Redis также должен быть запущен: `docker compose up -d --wait redis`. Образ Ledger содержит `budgets.json` и запускает существующую консольную демонстрацию; его нет в Compose и он не слушает HTTP-порт.

Если Docker сообщает `read-only file system` для метаданных BuildKit/containerd, это ошибка хранилища Engine: сборку и запуск нужно повторить после восстановления рабочего Docker. `docker compose config --quiet` проверяет конфигурацию без запуска контейнеров.

### Запуск без контейнеров

После старта БД/Redis и применения миграций можно запустить `go run .` из `gateway` с `DATABASE_URL` на localhost и `REDIS_ADDR=localhost:6379`. Демонстрация Ledger отдельно запускается из `ledger` командой `go run .`.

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
| `GET` | `/ping` | Проверка HTTP-процесса → `pong` |
| `POST` | `/api/transactions` | Создать транзакцию → таблица `expenses` |
| `POST` | `/api/transactions/bulk?workers=4` | Импорт массива через пул воркеров |
| `GET` | `/api/transactions` | Список из БД |
| `POST` | `/api/budgets` | UPSERT бюджета → таблица `budgets` |
| `GET` | `/api/budgets` | Список (кеш Redis ~20 с) |
| `GET` | `/api/reports/summary?from=&to=` | Параллельный отчёт по категориям за период |

Примеры:

```powershell
curl.exe -X POST http://localhost:8080/api/budgets -H "Content-Type: application/json" -d "{\"category\":\"food\",\"limit\":5000}"
curl.exe -X POST http://localhost:8080/api/transactions -H "Content-Type: application/json" -d "{\"amount\":450,\"category\":\"food\",\"description\":\"lunch\",\"date\":\"2025-09-10\"}"
curl.exe http://localhost:8080/api/transactions
curl.exe "http://localhost:8080/api/reports/summary?from=2025-01-01&to=2025-12-31"
```

Отчёт каждый раз рассчитывается из PostgreSQL без кеша. После перезапуска Gateway данные остаются в PostgreSQL.

## Тесты

Нужны PostgreSQL и Redis (те же `DATABASE_URL` / `REDIS_ADDR`). Интеграционные тесты пропускаются, если БД недоступна.

```powershell
go test -p 1 ./ledger/... ./gateway/... -cover -coverprofile=cover.out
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

Проверка суммы, вставка и изменение бюджета сериализованы для одной категории внутри экземпляра сервиса; разные категории могут обрабатываться параллельно. Для нескольких одновременно работающих экземпляров потребуется координация на уровне PostgreSQL.

## Проверка перед сдачей

Из корня репозитория:

```powershell
go test -p 1 ./ledger/... ./gateway/...
go vet ./ledger/... ./gateway/...
```

Для полной проверки поднимите PostgreSQL и Redis, примените миграции и повторите тесты и cURL-сценарии выше. Для проверки границы лимита установите бюджет 500, добавьте расход 400, затем расход 200: второй запрос должен вернуть `409` и `{"error":"budget exceeded"}`, а список расходов должен содержать только первую запись.

## Сводный отчёт

```powershell
curl.exe "http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31"
```

Пример ответа HTTP 200:

```json
{
  "from": "2026-01-01",
  "to": "2026-01-31",
  "categories": [
    {"category": "food", "total": 12.5},
    {"category": "transport", "total": 20}
  ],
  "grand_total": 32.5
}
```

Обе границы включены. В результат попадают категории с расходами за указанный период, в порядке названия; пустой отчёт содержит `categories: []` и `grand_total: 0`. Отсутствующие параметры, невозможная дата и `from > to` дают HTTP 400 с `{"error":"описание ошибки"}`.

Сервис получает категории через `DISTINCT`, затем запускает по горутине для каждой категории. Запросы сумм используют один контекст расчёта; ошибка одного запроса отменяет остальные. У каждой горутины свой элемент среза результатов, объединение происходит после `sync.WaitGroup.Wait()`. Пул PostgreSQL ограничивает число одновременно выполняющихся SQL-запросов.

Heartbeat раз в 400 мс пишет `report: calculating summary`. При завершении или отмене тикер останавливается, горутина завершается, в лог пишется `report: heartbeat stopped`. Отмена дополнительно фиксируется как `report: calculation canceled: context deadline exceeded` или `context canceled`. Сервис дожидается всех рабочих горутин и heartbeat перед возвратом.

## Таймауты запросов

Все API-ручки обёрнуты middleware с `context.WithTimeout` и `r.WithContext(ctx)`. По умолчанию таймаут **2 секунды**. До запуска Gateway его можно изменить:

```powershell
$env:REQUEST_TIMEOUT = "50ms"
cd gateway
go run .
```

Допустимы положительные значения формата Go duration (`2s`, `50ms`). При неверной настройке Gateway завершится с описанием ошибки. Чтобы вернуть значение по умолчанию, удалите переменную или установите `2s`, затем перезапустите Gateway.

При превышении таймаута или отмене контекста API использует один вариант: **HTTP 504 Gateway Timeout**:

```json
{"error":"request canceled or timed out"}
```

При физическом отключении клиента ответ может уже не дойти до него, но контекст всё равно отменяет работу. Методы сервиса и репозиториев принимают контекст; SQL использует `QueryContext`, `QueryRowContext`, `ExecContext`, Redis — тот же контекст с `ContextTimeoutEnabled`. Ожидание очереди проверки бюджета также прерывается по `ctx.Done()`.

Middleware буферизует JSON-ответ: частичный успешный ответ не смешивается с ошибкой таймаута, поздние записи отбрасываются. Он предназначен для JSON API, а не для потоковой передачи. Обработчики должны соблюдать контекст: Go не позволяет принудительно завершить горутину, игнорирующую отмену.

На маленьком объёме данных даже при 50 мс отчёт может успешно завершиться. Тест `TestReportCURL` проверяет обычный cURL-запрос к HTTP-серверу с настоящим PostgreSQL, а затем проверяет 504 при 50 мс с контролируемой задержкой зависимости. `TestPostgresReportAndCancellation` блокирует таблицу в тестовой БД, проверяет отмену настоящего SQL-запроса по дедлайну и успешность следующего запроса. Unit-тесты отдельно проверяют параллельность, завершение всех работников и heartbeat.

### Интеграционные проверки без Redis

Для проверки PostgreSQL и HTTP без кеша используйте отдельную тестовую БД с применёнными миграциями:

```powershell
$env:DATABASE_URL = "postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable"
goose -dir ./ledger/migrations postgres $env:DATABASE_URL up
$env:LEDGER_TEST_POSTGRES_ONLY = "1"
go test -p 1 ./ledger/... ./gateway/...
go test -v ./gateway/internal/api -run TestReportCURL
Remove-Item Env:LEDGER_TEST_POSTGRES_ONLY
```

Этот флаг влияет только на тестовую сборку через `ledger/testutil.NewPostgres`; обычный запуск фабрики по-прежнему подключает Redis. Тесты очищают таблицы, поэтому БД должна быть выделена только для тестирования. `-p 1` исключает одновременную очистку общей тестовой БД разными пакетами. Для проверки гонок при установленном C-компиляторе и включённом CGO: `go test -race -p 1 ./ledger/... ./gateway/...`.

## Пакетный импорт транзакций

`POST /api/transactions/bulk?workers=4` принимает один JSON-массив с полями одиночного POST. `workers` — целое число от 1 до 64, по умолчанию **4**. Если элементов меньше, число воркеров ограничивается размером массива. Неверный или повторный параметр workers, `null`, объект вместо массива и лишний JSON после массива дают HTTP 400. Пустой массив возвращает нулевую сводку и `errors: []`.

Пример cURL для PowerShell:

```powershell
$bulk = '[{"amount":10,"category":"food","description":"lunch","date":"2026-01-01"},{"amount":0,"category":"food","date":"2026-01-01"},{"amount":5,"category":"gifts","date":"2026-01-02"}]'
$bulk | curl.exe --silent --show-error -X POST "http://localhost:8080/api/transactions/bulk?workers=4" -H "Content-Type: application/json" --data-binary '@-'
```

Если бюджет позволяет сохранить положительные расходы, ответ **HTTP 200**, несмотря на отклонённый элемент:

```json
{
  "accepted": 2,
  "rejected": 1,
  "errors": [{"index": 1, "error": "transaction amount must be positive"}],
  "unprocessed": 0
}
```

Индексы считаются с нуля и относятся к исходному массиву; ошибки возвращаются по возрастанию индекса. Валидация, превышение бюджета и ошибка сохранения отклоняют соответствующий элемент, остальные продолжают обрабатываться. Если несколько расходов одной категории вместе превышают лимит, порядок принятых элементов зависит от планирования воркеров. Каждая успешная запись сохраняется отдельно, общей транзакции и отката всего массива нет.

Конвейер Ledger: отправитель передаёт задания в `jobs`, N воркеров вызывают `AddTransaction(ctx, tx)` и отправляют результат с индексом в `results`. После окончания отправки или отмены закрывается `jobs`. После `sync.WaitGroup.Wait()` закрывается `results`. Отдельная горутина-коллектор читает результаты до закрытия, накапливает счётчики через `atomic.AddInt64` и единолично дополняет срез ошибок. Импорт дожидается коллектора перед чтением сводки. Число воркеров ограничено, отдельная горутина на каждый элемент не создаётся.

Проверка бюджета и запись одной категории защищены общим механизмом сервиса, включая одиночные запросы и изменение бюджета. Используются 64 фиксированные блокировки по хешу категории: совпадения хеша могут сериализовать разные категории, но не нарушают лимит и не увеличивают память с каждым новым названием. Защита действует внутри одного экземпляра сервиса; несколько процессов требуют координации в PostgreSQL.

### Частичный результат при отмене

При `ctx.Done()` отправка и получение новых заданий прекращаются, SQL-запросы получают тот же контекст. Воркеры всё равно передают итог уже начатых операций коллектору. Сервис возвращает частичную сводку и `context.Canceled` либо `context.DeadlineExceeded`.

- `accepted` — число операций, завершившихся успешно.
- `rejected` — число начатых операций, завершившихся ошибкой, включая отмену.
- `unprocessed` — число элементов, обработка которых не начиналась.

Всегда выполняется `accepted + rejected + unprocessed = длина массива`. Gateway отвечает **HTTP 504**:

```json
{
  "error": "request canceled or timed out",
  "accepted": 1,
  "rejected": 1,
  "errors": [{"index": 1, "error": "context deadline exceeded"}],
  "unprocessed": 1
}
```

Таймаут по-прежнему 2 секунды, настраивается `REQUEST_TIMEOUT`. После отмены middleware даёт обработчику до **100 мс** на завершение конвейера и возврат частичной сводки. Если обработчик не успевает, возвращается обычный HTTP 504 с `{"error":"request canceled or timed out"}`. Частичный успешный HTTP-ответ не отправляется.

### Проверки импорта

```powershell
go test -race -p 1 ./ledger/... ./gateway/...
go vet ./ledger/... ./gateway/...
```

Для `-race` нужны `CGO_ENABLED=1` и доступный C-компилятор. Unit-тесты проверяют ограничение числа одновременно работающих воркеров, сохранение бюджета, индексы ошибок, отмену и частичный результат, завершение коллектора, HTTP 200/400/504 и ограниченное ожидание middleware.

Для проверки с PostgreSQL задайте отдельную мигрированную тестовую БД и `LEDGER_TEST_POSTGRES_ONLY=1`, как описано выше. `go test -v ./gateway/internal/api -run TestBulkImportCURL` выполняет cURL-импорт через настоящий HTTP-сервер: при бюджете 100 и 20 расходах по 10 принимаются ровно 10 записей, превышения бюджета и невалидная запись попадают в ошибки. Этот же интеграционный тест можно запускать с `-race`.

В этом окружении проверки выполнены с переносным Zig 0.13.0 и PostgreSQL без Redis. Для такого компилятора на Windows потребовались `CGO_ENABLED=1`, `CC` со значением `zig.exe cc -target x86_64-windows-gnu`, `CGO_LDFLAGS=-lapi-ms-win-core-synch-l1-2-0` и внешняя линковка:

```powershell
go test -race -ldflags=-linkmode=external -p 1 ./ledger/... ./gateway/...
```

Компилятор и кеши остаются в игнорируемом `.gotmp` и не входят в репозиторий. При обычном GCC/MinGW используйте стандартную команду `go test -race` выше.
