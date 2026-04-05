# Room Booking Service

Это тестовое задание на backend.

Сервис позволяет:
- админу создавать переговорки и расписание
- пользователю смотреть свободные слоты, бронировать и отменять свои брони

## Что есть в проекте

Сделано:
- `POST /dummyLogin`
- `GET /`
- `GET /_info`
- `GET /rooms/list`
- `POST /rooms/create`
- `POST /rooms/{roomId}/schedule/create`
- `GET /rooms/{roomId}/slots/list`
- `POST /bookings/create`
- `GET /bookings/my`
- `GET /bookings/list`
- `POST /bookings/{bookingId}/cancel`

По бизнес-логике:
- слот фиксированный, `30` минут
- расписание для комнаты можно создать только один раз
- без расписания слоты не создаются
- слот не может быть занят двумя активными бронями
- нельзя бронировать слот в прошлом
- отмена брони идемпотентная
- `/bookings/my` возвращает только будущие активные брони
- время хранится в UTC

## Стек

- Go
- PostgreSQL
- Docker Compose
- `net/http`

JWT сделан через `golang-jwt/jwt/v5`.

## Как запускать

### Через Docker

```bash
make up
```

После этого сервис доступен на `http://localhost:8080`.

### Локально

Нужен PostgreSQL на `localhost:5432`.

Создать базу:

```bash
createdb meeting_booking
```

Запустить сервис:

```bash
export DATABASE_URL=postgres://localhost:5432/meeting_booking?sslmode=disable
go run ./cmd/server
```

Если Postgres у тебя под другим пользователем:

```bash
export DATABASE_URL=postgres://$USER@localhost:5432/meeting_booking?sslmode=disable
go run ./cmd/server
```

## Полезные команды

Запуск тестов:

```bash
go test ./...
```

Покрытие:

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out | tail -n 1
```

Заполнить БД тестовыми данными:

```bash
make seed
```

Быстрая проверка основных ручек:

```bash
./scripts/smoke.sh
```

## Как сделаны слоты

По условию у слотов должны быть стабильные UUID, поэтому они хранятся в БД.

Я выбрал такой вариант:
- когда создаётся расписание, слоты сразу генерируются на ближайшие 14 дней
- когда запрашиваются слоты на конкретную дату, сервис дополнительно проверяет, что на эту дату они уже есть

Мне показалось это нормальным компромиссом: не нужно заранее генерировать всё подряд, но `slotId` при этом стабильный.

## Про conference link

Это допчасть, поэтому я сделал mock.

Логика такая:
- сначала бронь сохраняется в БД
- потом отдельно запрашивается `conferenceLink`

Если mock внешнего сервиса не ответил, сама бронь всё равно остаётся созданной, просто без ссылки.

## Nullable поля

В ответах поля `description`, `capacity`, `conferenceLink` возвращаются как `null`, если значения нет.

## Тесты

Есть:
- unit-тесты
- интеграционные тесты на сценарий создания комнаты, расписания и брони
- интеграционный тест на отмену брони
- тесты на Postgres-слой

Покрытие сейчас: `51.5%`

## Дополнительно

Сделано из дополнительного:
- mock для `conferenceLink`
- `Makefile`
- `.golangci.yaml`

Не делал:
- `/register`
- `/login`
- swagger codegen из аннотаций
- нагрузочное тестирование

## Файлы

OpenAPI лежит в [api.yaml](/Users/hozyain/Desktop/Тестовое%20в%20АВИТО/api.yaml)
