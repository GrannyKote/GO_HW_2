# Auth

Отдельный gRPC-процесс: регистрация и вход, PostgreSQL users, PBKDF2-HMAC-SHA256 и JWT HS256. HTTP-запросы принимает Gateway. Сервис не хранит пароль в открытом виде; JWT_SECRET, JWT_TTL и DATABASE_URL передаются через env.

Слои: internal/service (порт Users и сценарии), internal/repository (PostgreSQL), internal/grpcserver (транспорт). Общая инструкция — в [README](../README.md).
