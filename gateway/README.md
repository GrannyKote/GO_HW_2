# Gateway

HTTP API с проверкой JWT, ограничением HTTP-тела и таймаутом. Клиенты Auth и Ledger используют gRPC; Gateway не подключается к БД.

Запуск и все примеры — в [корневом README](../README.md). Контракт — [OpenAPI](openapi/openapi.json), также GET /openapi.json. Продакшен-конструктор NewAuthenticatedRouter защищает все /api/*; базовый NewRouter используется адаптерными тестами.

Локальные настройки: JWT_SECRET, AUTH_ADDR=127.0.0.1:50052, LEDGER_ADDR=127.0.0.1:50051, HTTP_PORT=8080, REQUEST_TIMEOUT=2s. Запуск из корня: go run ./gateway.
