# Ledger

gRPC-сервис с JWT interceptor, бизнес-правилами и PostgreSQL-репозиториями. HTTP-сервер отсутствует. Доменные сущности и валидация находятся в internal/domain, правила и worker pool — internal/service, SQL и кеш — internal/repository/pg.

Запуск и тесты — в [корневом README](../README.md). Миграции Goose применяются командой go run ./ledger/cmd/migrate либо одноразовым migrate в Compose. Кешируются отчёты по пользователю, версии данных и периоду с TTL 30 секунд, а также списки бюджетов с TTL 20 секунд; мутации атомарно увеличивают версию в БД. Проверка бюджета и запись защищены транзакционной PostgreSQL-блокировкой между процессами.

Локальные настройки: DATABASE_URL, JWT_SECRET, REDIS_ADDR=localhost:6379, GRPC_PORT=50051, REPORT_CACHE_TTL=30s. Запуск из корня: go run ./ledger. Демо CLI работает с legacy-разделом user_id=0 и не открывает его через API.
