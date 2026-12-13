# Gateway

HTTP-сервер на порту 8080. Все бизнес-эндпоинты вызывают Ledger через gRPC; модуль Ledger, SQL и Redis не импортируются. `/ping` возвращает `pong` без вызова бизнес-логики.

Локально: `LEDGER_ADDR=localhost:50051`, `HTTP_PORT=8080`, `REQUEST_TIMEOUT=2s`, `LEDGER_CONNECT_TIMEOUT=5s`, затем `go run ./gateway` из корня. В PowerShell переменные задаются через `$env:ИМЯ = "значение"`. Gateway ожидает готовности gRPC-транспорта при запуске; при ошибке завершает работу.

В Compose адрес `ledger:50051`; Gateway зависит от healthy Ledger. Сборка образа из корня: `docker build -t cashapp-gateway:local ./gateway`, дополнительные build contexts больше не требуются.

[Переменные, команды запуска и проверки HTTP](../README.md). [Общий protobuf-контракт](../proto/ledger/v1/ledger.proto). Генерация: `make proto`.

gRPC InvalidArgument → HTTP 400; FailedPrecondition/Aborted → 409; DeadlineExceeded/Canceled → 504; остальные → 500. HTTP DTO и маршруты CRUD, report и bulk сохранены. Частичная сводка отменённого bulk возвращается только при получении достоверных gRPC status details.
