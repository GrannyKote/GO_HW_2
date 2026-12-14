# Система аналитики личных трат

Go-микросервисы с Google Таблицами в качестве интерфейса:

```text
Google Sheets / Apps Script -> HTTPS -> Gateway -> gRPC -> Auth
                                           └-> gRPC -> Ledger -> PostgreSQL
                                                           └-> Redis
```

Gateway проверяет JWT, ограничивает тело запроса и передаёт токен в Ledger. Ledger повторно проверяет токен; SQL-запросы и ключи кеша изолированы по его `sub`. Auth хранит пользователей в PostgreSQL, хеширует пароли PBKDF2-HMAC-SHA256 (600000 итераций, случайная соль) и выдаёт JWT HS256 с `iss`, `aud`, `sub`, `iat`, `exp`.

## Быстрый запуск

Нужны Docker Engine с Linux-контейнерами и Docker Compose v2. Для локальной разработки — Go 1.27.1+. Сгенерированные protobuf-файлы включены в репозиторий; protoc для запуска не нужен.

```powershell
Copy-Item .env.example .env
# Сгенерировать случайный секрет и перенести результат в JWT_SECRET файла .env:
[Convert]::ToBase64String([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(48))
docker compose up -d --build --wait
curl.exe http://localhost:8080/ping
```

Для Bash: `cp .env.example .env`, секрет — `openssl rand -base64 48`.

Compose запускает PostgreSQL, Redis, одноразовый сервис `migrate` с Goose, затем Auth, Ledger и Gateway. При ошибке миграции приложения не запускаются. `/ping` отвечает `pong`. Данные PostgreSQL сохраняются в томе `pgdata18`; `docker compose down` том не удаляет. После изменения миграций повторите `docker compose up -d --build --wait` (при необходимости `docker compose run --rm migrate`).

Проверка:

```sh
docker compose ps -a
docker compose logs migrate auth ledger gateway
docker compose exec ledger /app/ledger healthcheck
docker compose exec auth /app/auth healthcheck
```

## Конфигурация

Все секреты и настройки берутся из env. `.env` исключён из Git.

| Переменная | Назначение |
|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Пользователь, пароль и БД контейнера |
| `DB_PORT` | Порт PostgreSQL на хосте, по умолчанию 5432 |
| `DATABASE_URL` | PostgreSQL для локальных программ и миграций |
| `LEDGER_DATABASE_URL` | PostgreSQL внутри Compose, хост `db`; используется также Auth |
| `REDIS_ADDR` | Redis для Ledger; в Compose `redis:6379`, локально `localhost:6379` |
| `REDIS_DB` | Номер Redis DB, по умолчанию `0` |
| `REDIS_PASSWORD` | Необязательный пароль; передаётся Ledger и Redis в Compose |
| `REPORT_CACHE_TTL` | TTL отчётов, по умолчанию `30s` |
| `JWT_SECRET` | Обязательный общий случайный секрет Auth/Gateway/Ledger, минимум 32 байта |
| `JWT_TTL` | Срок токена, по умолчанию `1h`; при истечении нужно снова войти |
| `LEDGER_ADDR` | gRPC Ledger для Gateway; в Compose `ledger:50051` |
| `AUTH_ADDR` | gRPC Auth для локального Gateway; в Compose `auth:50052` |
| `GRPC_PORT`, `AUTH_GRPC_PORT` | Порты gRPC Ledger и Auth |
| `HTTP_PORT` | HTTP-порт Gateway, по умолчанию 8080 |
| `LEDGER_CONNECT_TIMEOUT` | Ожидание соединения Gateway с Ledger, по умолчанию `5s` |
| `REQUEST_TIMEOUT` | Общий таймаут HTTP-запроса, по умолчанию `2s` |
| `PUBLIC_DOMAIN` | DNS-имя для профиля Compose `public` |

При изменении credentials БД согласуйте оба URL. При занятом 5432 измените `DB_PORT` и порт в хостовом `DATABASE_URL`; контейнерный URL остаётся на `db:5432`.

## API и авторизация

Интерактивный Swagger UI: **http://localhost:8080/docs/**. Откройте регистрацию или вход, выполните запрос через Try it out, скопируйте access_token и вставьте его в Authorize (без префикса Bearer). Статика включена в Gateway и работает без CDN.

Полная спецификация: [OpenAPI 3.0](gateway/openapi/openapi.json), также `GET /openapi.json`. Её можно открыть в Swagger Editor или импортировать в Postman. Без JWT доступны `/`, `/docs/*`, `/ping`, `/openapi.json`, регистрация и вход. Все `/api/*` требуют `Authorization: Bearer <token>`.

Пример PowerShell:

```powershell
$base = 'http://localhost:8080'
$credentials = @{email='demo@example.com'; password='demo-password-123'} | ConvertTo-Json
# Первый раз — регистрация; для существующего пользователя замените register на login.
$auth = Invoke-RestMethod "$base/auth/register" -Method Post -ContentType 'application/json' -Body $credentials
$headers = @{Authorization="Bearer $($auth.access_token)"}
Invoke-RestMethod "$base/api/budgets" -Method Post -Headers $headers -ContentType 'application/json' -Body '{"category":"food","limit":5000}'
Invoke-RestMethod "$base/api/transactions" -Method Post -Headers $headers -ContentType 'application/json' -Body '{"amount":450,"category":"food","description":"Lunch","date":"2026-01-10"}'
Invoke-RestMethod "$base/api/reports/summary?from=2026-01-01&to=2026-01-31" -Headers $headers
```

cURL (Bash, токен из ответа регистрации/входа):

```sh
curl -i http://localhost:8080/ping
curl -i -H 'Content-Type: application/json' -d '{"email":"demo@example.com","password":"demo-password-123"}' http://localhost:8080/auth/login
export TOKEN='<access_token из ответа>'
curl -i -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{"category":"food","limit":5000}' http://localhost:8080/api/budgets
curl -i -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{"amount":450,"category":"food","date":"2026-01-10"}' http://localhost:8080/api/transactions
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/budgets
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/transactions
curl -H "Authorization: Bearer $TOKEN" 'http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31'
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/transactions/export.csv -o transactions.csv
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: text/csv' --data-binary @examples/transactions.csv http://localhost:8080/api/transactions/import.csv
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '[{"amount":10,"category":"food","date":"2026-01-11"},{"amount":0,"category":"food","date":"2026-01-11"}]' 'http://localhost:8080/api/transactions/bulk?workers=4'
```

| Эндпоинт | Результат |
|---|---|
| `POST /auth/register`, `POST /auth/login` | JWT, тип Bearer и срок действия |
| `POST/GET /api/budgets` | Upsert по категории / список бюджетов пользователя |
| `POST/GET /api/transactions` | Создание траты / список трат пользователя |
| `GET /api/reports/summary?from=...&to=...` | Категории, суммы, бюджеты, проценты и общий итог |
| `GET /api/transactions/export.csv` | CSV всех транзакций текущего пользователя |
| `POST /api/transactions/import.csv` | CSV-импорт с результатами строк |
| `POST /api/transactions/bulk?workers=4` | Конкурентный JSON-импорт, 1–64 работника |

Ошибки: `{"error":"..."}`. Коды: 201 — создание/upsert/регистрация; 200 — чтение/вход/импорт; 400 — валидация; 401 — авторизация; 409 — превышение бюджета или занятый email; 404/405 — маршрут/метод; 500 — внутренняя ошибка; 503 — недоступен Auth или Ledger; 504 — отмена/таймаут. SQL-ошибки и пароли клиенту не раскрываются.

Суммы положительные, не более 999999999999.99, максимум два знака после запятой; дата обязательна и проверяется как YYYY-MM-DD. SQL хранит NUMERIC(14,2), сравнение лимита выполняется в PostgreSQL точно, суммирование в Go — в целых копейках. HTTP-тело ограничено 2 MiB, импорт — 10000 строками. Категория — до 100 байт, описание — до 2000 байт.

**Бюджет действует на все траты категории за всё время**, не сбрасывается ежемесячно. Трата без бюджета разрешена. Проверка лимита и вставка атомарны: транзакционная advisory-блокировка по пользователю и категории работает между экземплярами Ledger, включая случай отсутствующего бюджета. Отклонённая трата не записывается. Уменьшение бюджета ниже уже потраченного разрешено; последующие траты блокируются.

Отчёт включает обе границы периода и категории с бюджетом без расходов. `budget_percent = total за период / текущий budget * 100`, округление до двух знаков. Без бюджета `budget=0`, `budget_percent=0`. Например, расход 450 при бюджете 5000 даст 9%.

CSV — UTF-8 с обязательным заголовком `amount,category,description,date`, десятичная точка; кавычки/запятые в описании поддерживаются стандартным CSV. Перед записью проверяется структура всего файла: неверный заголовок, числовой формат или повреждённый CSV дают 400 без записей. Доменные ошибки отдельных строк и превышение бюджета возвращаются в `errors`. `index=0` — первая строка данных после заголовка. Bulk и CSV возвращают `accepted`, `rejected`, `unprocessed`, `errors`; успешные строки не откатываются при ошибках соседних. При отмене bulk сводка доступна только если gRPC успел доставить её; повторная отправка может создать дубликаты.

## Redis-кеш отчётов

Ключ содержит пользователя, версию данных и период: `report:summary:<user>:<version>:<from>:<to>`. Изменение бюджета/транзакции увеличивает версию в той же SQL-транзакции. Старые вычисления не могут перезаписать актуальный кеш; старые ключи удаляются по TTL. Redis недоступен во время запроса — отчёт вычисляется из PostgreSQL. При запуске Ledger проверяет доступность Redis.

Дважды выполните одинаковый запрос отчёта, затем добавьте транзакцию и повторите. В `docker compose logs ledger` будут `report cache miss`, затем `report cache hit`, после записи — снова `miss`. Тесты проверяют TTL, hit/miss, разделение пользователей, обновление после бюджета и траты, а также отказ кеша.

## Redis: демонстрация для экзамена по нереляционным БД

Ledger использует официальный клиент `github.com/redis/go-redis/v9`. Конфигурация: `REDIS_ADDR` (без env — `localhost:6379`), `REDIS_DB` (0), `REDIS_PASSWORD` (необязательно). После успешного PING логируется `redis connected addr=redis:6379 db=0`; пароль в лог не попадает. В Compose при заданном REDIS_PASSWORD Redis запускается с этим паролем, healthcheck авторизуется через REDISCLI_AUTH.

Кеш списка бюджетов — JSON, ключ `budgets:all:<user>:<version>`, TTL **20 секунд**. Кеш отчёта — JSON, ключ `report:summary:<user>:<version>:<from>:<to>`, TTL **30 секунд** по умолчанию (REPORT_CACHE_TTL). Пользователь в ключе обеспечивает изоляцию аккаунтов. Версия увеличивается атомарно с записью в PostgreSQL: после SetBudget следующий ListBudgets и отчёт читают новую версию. Устаревший параллельный запрос может записать только старый ключ; он исчезнет по TTL. Общий ключ `budgets:all` для всех пользователей здесь небезопасен, поэтому он дополнен namespace.

При промахе данные загружаются из PostgreSQL и записываются с TTL; при попадании JSON десериализуется и возвращается. Для определения версии читается только счётчик из БД: повторного запроса списка бюджетов или расчёта сумм на hit нет. Повреждённый JSON и ошибка Redis приводят к чтению из PostgreSQL. В логах явно видны `budgets cache miss/hit/set` и `report cache miss/hit/set`, для set указан TTL.

После запуска Compose выполните:

```powershell
./scripts/demo-redis.ps1
# Если REDIS_DB изменён: ./scripts/demo-redis.ps1 -RedisDB 3
```

[Скрипт демонстрации](scripts/demo-redis.ps1) создаёт отдельный сгенерированный аккаунт, бюджет food=1000 и трату 125. Два вызова ListBudgets показывают miss → hit, два отчёта — miss → hit (total=125, budget_percent=12.5). Затем бюджет меняется на 2000, сразу возвращаются новый лимит и 6.25%, что подтверждает инвалидацию. Скрипт выводит ключи только своего пользователя, их реальный TTL и соответствующие строки логов. Пароли и JWT в вывод не попадают. Тестовые записи остаются в отдельном аккаунте, существующие данные не очищаются.

Дополнительные команды:

```sh
docker compose exec redis redis-cli PING
docker compose logs ledger
# Вместо полного имени ключа подставьте имя из вывода demo-redis.ps1:
docker compose exec redis redis-cli -n 0 TTL budgets:all:USER:VERSION
docker compose exec redis redis-cli -n 0 GET report:summary:USER:VERSION:2026-01-01:2026-01-31
```

| Критерий экзамена | Подтверждение |
|---|---|
| Redis запущен, параметры REDIS_* (1) | Compose Redis 7, PING, env, лог подключения |
| Клиент в Ledger, отчёт с TTL (4) | internal/cache, CachedReport, JSON и SET с TTL |
| Демонстрация hit/miss (4) | demo-redis.ps1, логи повторных HTTP-вызовов и TTL |
| Кеш ListBudgets (1) | JSON, TTL 20s, версия после SetBudget, тесты |

Тесты на отдельной мигрированной БД (`LEDGER_TEST_POSTGRES_ONLY=1`) проверяют hit, истечение TTL, инвалидацию, разделение пользователей, защиту от устаревшей записи, повреждённый JSON, отказ Redis и подключение с паролем к выбранной REDIS_DB. Доступный стенд дополнительно проверяется на настоящем Redis 7 в Docker.

## Google Таблицы

Исходники: [Code.gs](integrations/google-sheets/Code.gs), [appsscript.json](integrations/google-sheets/appsscript.json). Функция `setupSheets` создаёт готовый пример с листами Transactions, Budgets, Settings, Report; существующие данные не перезаписывает.

1. Разверните публичный HTTPS API по инструкции ниже. Google не может обращаться к вашему localhost.
2. Создайте личную Google Таблицу, откройте «Расширения → Apps Script», вставьте Code.gs. В настройках редактора включите показ манифеста appsscript.json и замените его предоставленным файлом.
3. Сохраните, запустите `setupSheets`, разрешите доступ к таблице и внешним HTTP-запросам. Перезагрузите таблицу: появится меню «Личные траты».
4. Выберите «Адрес API», затем «Регистрация» или «Войти». Email/пароль вводятся в диалогах; пароль виден при вводе, но не сохраняется. JWT и адрес хранятся в User Properties, а не в ячейках.
5. «Отправить новые строки» сначала создаёт бюджеты, затем транзакции. Успешные строки получают SENT и id. Не очищайте SENT для повторной отправки той же траты: API создания не идемпотентен.
6. Для автоматики выберите «Включить отправку при редактировании». Это устанавливаемый trigger, которому разрешён UrlFetchApp; простой onEdit не используется. После заполнения обязательных колонок новая строка отправится автоматически.
7. В Settings задайте from/to. «Получить отчёт» заполнит Report суммами, процентами и итогом.

Trigger выполняется от имени установившего его пользователя. Используйте отдельную личную копию таблицы для каждого аккаунта; не давайте посторонним права редактора такой таблицы. В общей таблице отключите trigger и запускайте операции вручную. После истечения токена снова войдите. Для CHECK/PROCESSING сначала проверьте список транзакций в API: сетевой сбой мог произойти после записи. Только после проверки исправьте строку и очистите статус. Для изменения бюджета отредактируйте его строку; уже отправленная транзакция не отправляется повторно автоматически.

## Демонстрация для сдачи

1. В новой личной таблице выполните шаги подключения и регистрации. Созданный пример: бюджет food=5000, трата food=450 от 2026-01-10.
2. Отправьте строки. В Report за январь получите food: total=450, budget=5000, budget_percent=9, grand_total=450.
3. Включите trigger, добавьте новую строку: 100, food, Coffee, 2026-01-11. Дождитесь SENT. Новый отчёт: 550 и 11%.
4. Добавьте food=5000: ожидается CHECK с HTTP 409; запись не создаётся, отчёт остаётся 550.
5. Повторно получите тот же отчёт: покажите cache hit в логах Ledger. Покажите CSV-экспорт и импорт examples/transactions.csv через API.
6. Приложите ссылку на вашу копию таблицы и короткую запись экрана/скриншоты. До предоставления доступа удалите личные данные и отключите установленный trigger.

Скрипт создаёт пример таблицы в вашем аккаунте; публичный адрес, сама облачная таблица и запись экрана создаются в вашем окружении, а не автоматически при сборке репозитория.

## Публичный HTTPS

На сервере с публичным IP настройте A/AAAA-запись домена, разрешите входящие 80/443, задайте `PUBLIC_DOMAIN=finance.example.com` и случайные секреты в .env:

```sh
docker compose --profile public up -d --build --wait
```

Caddy автоматически получает TLS-сертификат и проксирует Gateway. В Google укажите https://finance.example.com. Порты gRPC наружу не опубликованы. Порты 5432/6379/8080 привязаны к 127.0.0.1; извне публикуются только 80/443 профиля public. Для разовой демонстрации допустим HTTPS-туннель к localhost:8080; адрес туннеля нужно ввести в меню таблицы заново после его изменения.

## Архитектура и миграция существующих данных

- `proto/` — контракты Ledger и Auth; `*/ledger/v1`, `*/auth/v1` — сгенерированный транспорт.
- `gateway/internal/api` — HTTP/CSV, JWT middleware; `ledgerclient`, `authclient` — gRPC-адаптеры.
- `ledger/internal/domain` — сущности и валидация; `service` — правила и worker pool; `repository/pg` — SQL/кеш; `grpcserver` — транспорт.
- `auth/internal/service` — регистрация/вход через порт Users; `repository` — SQL; `grpcserver` — адаптер.
- `shared/security` — JWT, передача контекста и хеширование паролей.
- `ledger/migrations`, `ledger/cmd/migrate` — embedded SQL и Goose.

Миграция не приписывает старые траты случайному новому пользователю. Существующие записи остаются в закрытом legacy-разделе user_id=0, недоступном через JWT. Для переноса зарегистрируйте владельца и явно перенесите его записи средствами SQL после резервной копии. Откат миграции с несколькими одинаковыми категориями разных пользователей намеренно завершится ошибкой, сохраняя данные.

## Разработка и проверки

```sh
make build
make test
make test-race
go vet ./shared/... ./auth/... ./ledger/... ./gateway/...
```

Без Make: `go build -o bin/gateway ./gateway`, аналогично Auth и Ledger; миграции — `go run ./ledger/cmd/migrate`. Для локального запуска задайте DATABASE_URL, JWT_SECRET, REDIS_ADDR=localhost:6379, AUTH_ADDR=127.0.0.1:50052, LEDGER_ADDR=127.0.0.1:50051 и запустите три процесса. `.env` загружается Compose/Make; `go run` использует окружение процесса.

**Интеграционные тесты очищают финансовые таблицы. Используйте только отдельную тестовую БД.** Пример PowerShell после её создания:

```powershell
$env:DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp_test?sslmode=disable'
go run ./ledger/cmd/migrate
$env:LEDGER_TEST_POSTGRES_ONLY='1'
$env:LEDGER_SYSTEM_TEST='1'
make build
go test -count=1 -p 1 '-coverprofile=cover.out' ./shared/... ./auth/... ./ledger/... ./gateway/...
go tool cover '-func=cover.out'
```

Проверяются валидация, точность копеек, бюджеты, ошибки, worker pool и отмена, HTTP и настоящий gRPC, SQL-блокировки между независимыми сервисами, JWT, изоляция, отчёты и CSV. Сквозной тест запускает три производственных бинарника и проверяет сохранность после перезапуска Ledger. В тестах кеша используется miniredis (совместимый Redis protocol server), в Compose — настоящий Redis 7. Без флага БД SQL-тесты пропускаются; без LEDGER_SYSTEM_TEST пропускается запуск трёх процессов.

Для `-race` нужен C-компилятор. Linux CI в `.github/workflows/test.yml` запускает race detector с настоящей PostgreSQL. В текущем Windows-окружении ThreadSanitizer завершался до тестов с `failed to allocate ... error code: 87`, даже с Zig; это ограничение запуска не является успешной проверкой отсутствия гонок. При заполненном C: задайте TEMP/TMP/GOTMPDIR на диске со свободным местом.

Для обновления protobuf установите protoc, protoc-gen-go и protoc-gen-go-grpc, затем выполните `make proto`. Docker-сборка запускается из корня: `docker build -f gateway/Dockerfile -t cashapp-gateway .`, аналогично Ledger/Auth. Общий модуль shared копируется в каждый build context.
