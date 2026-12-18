# Docker и Docker Compose для сервиса заказов

## Дополнительный материал к итоговому проекту

Этот материал поможет выполнить два связанных задания со звёздочкой:

1. Упаковать Go-приложение в Docker-образ.
2. Запускать приложение, PostgreSQL и миграции через Docker Compose.

После выполнения задания должна работать команда:

```bash
docker compose up --build
```

Она должна:

- собрать Go-приложение;
- запустить PostgreSQL;
- дождаться готовности базы данных;
- применить миграции;
- запустить приложение;
- предоставить REST API на порту `8080`;
- корректно остановить приложение по `SIGTERM`.

Если выполнено задание по gRPC, Compose также может публиковать порт `9090`.

---

## 1. Основные понятия

### Docker image

Image — неизменяемый шаблон, из которого создаются контейнеры. В образе находятся:

- скомпилированное приложение;
- необходимые системные файлы и библиотеки;
- инструкция запуска;
- метаданные образа.

### Container

Container — запущенный экземпляр image.

Из одного образа можно создать несколько контейнеров. Изменения внутри контейнера обычно не должны считаться постоянным хранилищем данных.

### Dockerfile

`Dockerfile` описывает, как собрать один image:

```text
исходный код → сборка → исполняемый файл → runtime image
```

### Docker Compose

`compose.yaml` описывает совместный запуск нескольких контейнеров:

```text
app + PostgreSQL + migrations
```

### Volume

Volume хранит данные независимо от жизненного цикла контейнера. Для PostgreSQL volume нужен, чтобы заказы не исчезали после пересоздания контейнера базы данных.

### Network

Compose создаёт общую сеть. Сервисы обращаются друг к другу по именам из `compose.yaml`:

```text
app → db:5432
```

Внутри контейнера `localhost` означает сам контейнер, а не компьютер и не соседний контейнер.

---

## 2. Как будет устроен запуск

```text
docker compose up --build
          │
          ▼
  PostgreSQL container
          │ healthcheck: pg_isready
          ▼
  migrations container
          │ goose up завершился с code 0
          ▼
  application container
          │ healthcheck: GET /health
          ▼
  REST API доступен на localhost:8080
```

Миграции выполняются отдельным одноразовым контейнером. Основное приложение не стартует, пока миграции не завершились успешно.

---

## 3. Проверка инструментов

Проверьте Docker:

```bash
docker version
```

Проверьте Docker Compose V2:

```bash
docker compose version
```

Используйте команду с пробелом:

```bash
docker compose
```

Старая отдельная команда `docker-compose` может отсутствовать или вести себя иначе.

---

## 4. Multi-stage Dockerfile

Создайте `Dockerfile` в корне проекта:

```dockerfile
# syntax=docker/dockerfile:1

ARG GO_VERSION=1.22
ARG ALPINE_VERSION=3.20

FROM golang:${GO_VERSION}-alpine AS source

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

FROM source AS test
RUN go test ./...

FROM test AS build

ARG TARGETOS
ARG TARGETARCH

RUN CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH} \
    go build \
      -trimpath \
      -ldflags="-s -w" \
      -o /out/order-service \
      ./cmd/api

FROM golang:${GO_VERSION}-alpine AS goose-build

ARG GOOSE_VERSION=v3.20.0

RUN CGO_ENABLED=0 \
    GOBIN=/out \
    go install github.com/pressly/goose/v3/cmd/goose@${GOOSE_VERSION}

FROM alpine:${ALPINE_VERSION} AS migration

RUN addgroup -S app \
    && adduser -S -G app -u 10001 app \
    && apk add --no-cache ca-certificates tzdata

COPY --from=goose-build /out/goose /usr/local/bin/goose
COPY --chown=app:app migrations /migrations

USER app

ENTRYPOINT ["goose"]

FROM alpine:${ALPINE_VERSION} AS runtime

RUN addgroup -S app \
    && adduser -S -G app -u 10001 app \
    && apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=build --chown=app:app /out/order-service /app/order-service

USER app

EXPOSE 8080
EXPOSE 9090

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=5 \
  CMD wget -qO- http://127.0.0.1:8080/health >/dev/null || exit 1

ENTRYPOINT ["/app/order-service"]
```

Если точка входа находится не в `./cmd/api`, замените путь в `go build`.

Если проект не использует gRPC, строку `EXPOSE 9090` можно убрать.

### Этапы Dockerfile

| Stage | Назначение |
|---|---|
| `source` | Загрузка модулей и копирование исходного кода |
| `test` | Запуск `go test ./...` |
| `build` | Компиляция приложения |
| `goose-build` | Сборка утилиты миграций |
| `migration` | Образ одноразового контейнера миграций |
| `runtime` | Минимальный образ приложения |

В финальном runtime-образе отсутствуют:

- исходный код;
- Go-компилятор;
- кэш модулей;
- инструменты сборки;
- Git-репозиторий.

### Почему сначала копируются `go.mod` и `go.sum`

Docker может повторно использовать слой с загруженными зависимостями, пока файлы модулей не изменились:

```dockerfile
COPY go.mod go.sum ./
RUN go mod download
COPY . .
```

Изменение одного `.go`-файла не заставит каждый раз загружать все зависимости заново.

### Почему используется exec form

Правильно:

```dockerfile
ENTRYPOINT ["/app/order-service"]
```

Нежелательно:

```dockerfile
ENTRYPOINT /app/order-service
```

Exec form запускает приложение напрямую. Сигнал `SIGTERM` приходит Go-процессу, поэтому реализованный graceful shutdown может сработать корректно.

### Почему контейнер запускается не от root

По умолчанию процесс контейнера может работать от root. В примере создаётся отдельный пользователь:

```dockerfile
USER app
```

Приложению заказов не нужны системные привилегии.

### Что делает `EXPOSE`

`EXPOSE 8080` документирует порт образа, но не публикует его на компьютере пользователя.

Публикация выполняется через `docker run -p` или секцию `ports` в Compose.

---

## 5. `.dockerignore`

Создайте `.dockerignore`:

```dockerignore
.git
.gitignore
.env
.env.*
!.env.example
.idea
.vscode
.DS_Store

bin/
dist/
build/
coverage/
*.out
*.test
*.log

docker-compose*.yml
docker-compose*.yaml
compose*.yml
compose*.yaml
compose.override.yaml

README*.md
```

Не добавляйте в build context:

- `.git`;
- локальный `.env`;
- бинарные файлы;
- логи;
- результаты тестов;
- настройки IDE.

Файл `.env.example` можно оставить в контексте, потому что он не содержит настоящих секретов. Однако приложению он не нужен внутри runtime-образа: multi-stage build копирует туда только бинарник.

Если документация встраивается в бинарник через `go:embed`, не исключайте соответствующие файлы из build context. Например, каталог `docs/` в сервисе заказов должен оставаться доступным на этапе компиляции.

---

## 6. Сборка Docker-образа

Соберите runtime-образ:

```bash
docker build \
  --target runtime \
  -t go-orders:local \
  .
```

Проверьте наличие образа:

```bash
docker image ls go-orders
```

Проверьте, под каким пользователем запускается контейнер:

```bash
docker image inspect go-orders:local \
  --format '{{.Config.User}}'
```

Ожидается пользователь `app`.

Сборка выполняет `go test ./...`. Если тесты падают, image не должен собираться.

### Сборка без кэша для диагностики

```bash
docker build \
  --no-cache \
  --progress=plain \
  --target runtime \
  -t go-orders:local \
  .
```

Обычно `--no-cache` не нужен. Используйте его, когда подозреваете, что проблема скрывается старым слоем.

---

## 7. Почему для полного запуска удобнее Compose

Приложение проверяет PostgreSQL при старте. Для одиночного `docker run` пришлось бы вручную:

- создавать сеть;
- запускать PostgreSQL;
- ждать его готовности;
- применять миграции;
- формировать `DATABASE_URL`;
- запускать приложение;
- публиковать порт.

Compose описывает этот процесс декларативно в одном файле.

---

## 8. Файл `.env.example`

Добавьте переменные для локального Compose-запуска:

```dotenv
POSTGRES_DB=orders
POSTGRES_USER=orders
POSTGRES_PASSWORD=change-me-locally
POSTGRES_PORT=5432

HTTP_PORT=8080
GRPC_PORT=9090

DB_MAX_CONNS=10
DB_MIN_CONNS=2
DB_MAX_CONN_LIFETIME=30m
DB_QUERY_TIMEOUT=3s

WORKER_COUNT=4
WORKER_QUEUE_SIZE=32
WORKER_TASK_DELAY=200ms
SHUTDOWN_TIMEOUT=10s
```

Создайте локальный файл:

```bash
cp .env.example .env
```

Замените учебный пароль в `.env` и убедитесь, что `.env` находится в `.gitignore`:

```gitignore
.env
.env.*
!.env.example
```

`.env.example` содержит только шаблон. Настоящие значения в него не помещаются.

Если выполнено задание по JWT, добавьте названия переменных без реальных значений:

```dotenv
JWT_SECRET=replace-with-random-secret
JWT_TTL=15m
AUTH_LOGIN=student
AUTH_PASSWORD_HASH=replace-with-bcrypt-hash
```

---

## 9. Полный `compose.yaml`

Создайте `compose.yaml` в корне проекта:

```yaml
name: go-orders

services:
  db:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: ${POSTGRES_DB:-orders}
      POSTGRES_USER: ${POSTGRES_USER:-orders}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?POSTGRES_PASSWORD must be set}
    ports:
      - "127.0.0.1:${POSTGRES_PORT:-5432}:5432"
    volumes:
      - postgres_data:/var/lib/postgresql/data
    healthcheck:
      test:
        - CMD-SHELL
        - pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}
      interval: 5s
      timeout: 3s
      retries: 10
      start_period: 5s
    restart: unless-stopped

  migrate:
    build:
      context: .
      target: migration
    environment:
      DATABASE_URL: "postgres://${POSTGRES_USER:-orders}:${POSTGRES_PASSWORD:?POSTGRES_PASSWORD must be set}@db:5432/${POSTGRES_DB:-orders}?sslmode=disable"
    command:
      - -dir
      - /migrations
      - postgres
      - "postgres://${POSTGRES_USER:-orders}:${POSTGRES_PASSWORD:?POSTGRES_PASSWORD must be set}@db:5432/${POSTGRES_DB:-orders}?sslmode=disable"
      - up
    depends_on:
      db:
        condition: service_healthy
    restart: "no"

  app:
    build:
      context: .
      target: runtime
    environment:
      HTTP_ADDR: ":8080"
      DATABASE_URL: "postgres://${POSTGRES_USER:-orders}:${POSTGRES_PASSWORD:?POSTGRES_PASSWORD must be set}@db:5432/${POSTGRES_DB:-orders}?sslmode=disable"
      DB_MAX_CONNS: ${DB_MAX_CONNS:-10}
      DB_MIN_CONNS: ${DB_MIN_CONNS:-2}
      DB_MAX_CONN_LIFETIME: ${DB_MAX_CONN_LIFETIME:-30m}
      DB_QUERY_TIMEOUT: ${DB_QUERY_TIMEOUT:-3s}
      WORKER_COUNT: ${WORKER_COUNT:-4}
      WORKER_QUEUE_SIZE: ${WORKER_QUEUE_SIZE:-32}
      WORKER_TASK_DELAY: ${WORKER_TASK_DELAY:-200ms}
      SHUTDOWN_TIMEOUT: ${SHUTDOWN_TIMEOUT:-10s}
    ports:
      - "127.0.0.1:${HTTP_PORT:-8080}:8080"
      # Раскомментируйте после реализации gRPC.
      # - "127.0.0.1:${GRPC_PORT:-9090}:9090"
    depends_on:
      db:
        condition: service_healthy
      migrate:
        condition: service_completed_successfully
    healthcheck:
      test:
        - CMD
        - wget
        - -qO-
        - http://127.0.0.1:8080/health
      interval: 10s
      timeout: 3s
      retries: 5
      start_period: 5s
    stop_grace_period: 15s
    restart: unless-stopped
    read_only: true
    tmpfs:
      - /tmp
    security_opt:
      - no-new-privileges:true

volumes:
  postgres_data:
```

В Compose V2 поле `version` больше не требуется.

Если приложение после задания gRPC ожидает `GRPC_ADDRESS`, добавьте:

```yaml
environment:
  GRPC_ADDRESS: ":9090"
```

и раскомментируйте публикацию порта `9090`.

Если приложение использует JWT, добавьте в `app.environment` ссылки на локальные значения:

```yaml
JWT_SECRET: ${JWT_SECRET:?JWT_SECRET must be set}
JWT_TTL: ${JWT_TTL:-15m}
AUTH_LOGIN: ${AUTH_LOGIN:-student}
AUTH_PASSWORD_HASH: ${AUTH_PASSWORD_HASH:?AUTH_PASSWORD_HASH must be set}
```

---

## 10. Разбор Compose-файла

### Сервис `db`

```yaml
db:
  image: postgres:16-alpine
```

Используется готовый образ PostgreSQL. База, пользователь и пароль задаются переменными окружения.

Порт опубликован только на loopback-интерфейсе:

```yaml
ports:
  - "127.0.0.1:5432:5432"
```

Это делает PostgreSQL доступным локальным инструментам, но не публикует его на всех сетевых интерфейсах компьютера.

### Healthcheck PostgreSQL

```yaml
healthcheck:
  test:
    - CMD-SHELL
    - pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}
```

Двойной знак `$` нужен, чтобы Compose не подставил переменную на хосте. Один `$` попадёт внутрь контейнера, где shell прочитает `POSTGRES_USER` и `POSTGRES_DB`.

### Сервис `migrate`

Это одноразовый контейнер. Он:

1. Ждёт healthy-состояния PostgreSQL.
2. Запускает `goose up`.
3. Завершается с кодом `0` при успехе.
4. Блокирует запуск приложения при ошибке миграций.

### Сервис `app`

Приложение зависит от двух условий:

```yaml
depends_on:
  db:
    condition: service_healthy
  migrate:
    condition: service_completed_successfully
```

Обычная короткая запись:

```yaml
depends_on:
  - db
```

гарантирует порядок создания контейнеров, но не означает, что PostgreSQL уже принимает запросы.

### Почему hostname базы — `db`

Внутри Compose-сети имя сервиса становится DNS-именем:

```text
postgres://orders:password@db:5432/orders
```

Неправильно внутри контейнера приложения:

```text
postgres://orders:password@localhost:5432/orders
```

`localhost` внутри `app` указывает на контейнер `app`, а PostgreSQL работает в другом контейнере.

Поскольку пароль входит в URI, специальные символы в нём должны быть URL-encoded. Для локального учебного окружения проще использовать длинный случайный пароль из букв и цифр.

### Volume PostgreSQL

```yaml
volumes:
  - postgres_data:/var/lib/postgresql/data
```

Контейнер базы можно пересоздать, а named volume останется. Поэтому данные сохраняются между обычными `down` и `up`.

### Read-only filesystem

```yaml
read_only: true
tmpfs:
  - /tmp
```

Приложение не может случайно записывать произвольные файлы в image layer. Для временных файлов доступен `/tmp` в памяти.

Если приложение действительно должно сохранять файлы, подключите отдельный volume только к нужной директории, а не отключайте ограничение без объяснения.

### `stop_grace_period`

Compose отправляет `SIGTERM`, а затем ждёт указанный период перед принудительной остановкой.

Значение должно быть немного больше внутреннего `SHUTDOWN_TIMEOUT`:

```text
SHUTDOWN_TIMEOUT=10s
stop_grace_period=15s
```

Так приложение успевает завершить HTTP-запросы, Worker Pool и соединения с БД.

---

## 11. Проверка конфигурации до запуска

Проверьте итоговую модель Compose:

```bash
docker compose config
```

Команда помогает обнаружить:

- синтаксическую ошибку YAML;
- отсутствующую обязательную переменную;
- неверный отступ;
- неправильное имя сервиса;
- результат подстановки переменных.

Не публикуйте вывод `docker compose config`: после подстановки он может содержать локальные пароли и JWT-секреты.

Просмотреть только используемые источники переменных можно командой:

```bash
docker compose config --environment
```

---

## 12. Запуск окружения

Запустите:

```bash
docker compose up --build
```

Для запуска в фоне:

```bash
docker compose up --build -d
```

Проверьте состояние:

```bash
docker compose ps
```

Ожидаемая картина:

- `db` — running и healthy;
- `migrate` — exited с кодом `0`;
- `app` — running и healthy.

Проверка REST API:

```bash
curl -i http://localhost:8080/health
```

Swagger:

```text
http://localhost:8080/swagger/
```

---

## 13. Работа с логами

Все сервисы:

```bash
docker compose logs
```

Только приложение:

```bash
docker compose logs -f app
```

Только миграции:

```bash
docker compose logs migrate
```

Последние 100 строк PostgreSQL:

```bash
docker compose logs --tail=100 db
```

Остановить просмотр `-f` можно через `Ctrl+C`. Это не останавливает контейнеры, запущенные с `-d`.

---

## 14. Выполнение команд внутри контейнера

Проверить пользователя приложения:

```bash
docker compose exec app id
```

Ожидается UID `10001`, а не `0`.

Открыть `psql` внутри PostgreSQL. Команда запускается через shell контейнера, потому что локальный shell хоста не обязан содержать `POSTGRES_USER` и `POSTGRES_DB`:

```bash
docker compose exec db \
  sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

Проверить таблицы:

```sql
\dt
```

Выйти:

```sql
\q
```

---

## 15. Управление миграциями

Посмотреть состояние миграций. Переменная `DATABASE_URL` раскрывается внутри контейнера, где она задана секцией `environment`:

```bash
docker compose run --rm --entrypoint sh migrate -c \
  'goose -dir /migrations postgres "$DATABASE_URL" status'
```

Откатить одну миграцию:

```bash
docker compose run --rm --entrypoint sh migrate -c \
  'goose -dir /migrations postgres "$DATABASE_URL" down'
```

Снова применить:

```bash
docker compose run --rm --entrypoint sh migrate -c \
  'goose -dir /migrations postgres "$DATABASE_URL" up'
```

После изменения схемы создавайте новый файл миграции. Не редактируйте уже применённую миграцию в существующем окружении.

---

## 16. Остановка и повторный запуск

Корректная остановка:

```bash
docker compose down
```

Compose отправит приложению `SIGTERM`. В логах должны появиться сообщения о graceful shutdown.

Повторный запуск:

```bash
docker compose up -d
```

Named volume сохраняется, поэтому ранее созданные заказы должны остаться в PostgreSQL.

### Удаление данных

Команда:

```bash
docker compose down -v
```

удаляет контейнеры и named volumes проекта. Данные PostgreSQL будут потеряны.

Используйте `-v` только для намеренного сброса локальной учебной базы.

---

## 17. Проверка сохранности данных

1. Запустите окружение.
2. Создайте заказ через REST API.
3. Запомните ID.
4. Выполните:

```bash
docker compose down
docker compose up -d
```

5. Получите заказ повторно.

Если заказ исчез, проверьте:

- используется ли named volume;
- подключён ли он к `/var/lib/postgresql/data`;
- не выполнялась ли команда `down -v`;
- не изменилось ли имя Compose-проекта.

---

## 18. Проверка graceful shutdown

Откройте логи:

```bash
docker compose logs -f app
```

В другом терминале выполните:

```bash
docker compose stop app
```

Проверьте, что:

- приложение получило `SIGTERM`;
- перестало принимать новые запросы;
- дождалось активных запросов и worker-ов в пределах таймаута;
- закрыло соединения PostgreSQL;
- завершилось без panic;
- Docker не был вынужден сразу применять `SIGKILL`.

После проверки:

```bash
docker compose start app
```

---

## 19. Локальный `.env` и настоящие секреты

Для учебного локального Compose допустимо передавать пароль PostgreSQL и JWT-секрет через локальный `.env`, который исключён из Git.

Но переменные окружения контейнера нельзя считать полноценным production secret storage: человек с доступом к Docker может просмотреть конфигурацию контейнера.

Для production используются специализированные механизмы:

- Docker secrets;
- Kubernetes Secrets с настроенным шифрованием и контролем доступа;
- Vault;
- secret manager облачного провайдера.

Минимальные требования учебного проекта:

- реальных секретов нет в `compose.yaml`;
- реальных секретов нет в `Dockerfile`;
- `.env` отсутствует в Git;
- `.env.example` содержит только шаблоны;
- секреты не передаются через `ARG` при сборке image;
- секреты не выводятся в логах.

### Почему нельзя использовать build args для секретов

Плохо:

```dockerfile
ARG JWT_SECRET
RUN echo "$JWT_SECRET" > /app/secret
```

Секрет может попасть в слой образа или историю сборки. Runtime-секрет не нужен на этапе компиляции.

---

## 20. Проверка безопасности образа

Проверить пользователя:

```bash
docker compose exec app id
```

Проверить read-only filesystem:

```bash
docker compose exec app sh -c 'touch /app/test-file'
```

Операция должна завершиться ошибкой.

Проверить, что `/tmp` доступен:

```bash
docker compose exec app sh -c 'touch /tmp/test-file && rm /tmp/test-file'
```

Проверить историю слоёв:

```bash
docker history go-orders:local
```

В командах и слоях не должно быть настоящих секретов.

Проверить содержимое runtime-образа:

```bash
docker run --rm --entrypoint sh go-orders:local -c 'find /app -maxdepth 2 -type f'
```

В `/app` должен находиться бинарник приложения, а не исходный код и `.git`.

---

## 21. Интеграционные тесты с Compose

После запуска окружения можно выполнить PostgreSQL-интеграционные тесты из отдельного Go-контейнера или с хоста.

С хоста:

```bash
export TEST_DATABASE_URL="postgres://orders:<password>@localhost:5432/orders?sslmode=disable"
go test ./...
```

Значение пользователя, пароля, порта и базы должно совпадать с локальным `.env`.

Не направляйте разрушающие интеграционные тесты на базу с важными данными. Лучше использовать отдельную тестовую БД или отдельный Compose-проект.

Пример отдельного имени проекта:

```bash
docker compose -p go-orders-test up -d db
```

Имя проекта влияет на имена контейнеров, сети и volume.

---

## 22. Часто используемые команды

| Задача | Команда |
|---|---|
| Проверить конфигурацию | `docker compose config` |
| Собрать и запустить | `docker compose up --build` |
| Запустить в фоне | `docker compose up --build -d` |
| Посмотреть состояние | `docker compose ps` |
| Смотреть логи приложения | `docker compose logs -f app` |
| Пересобрать приложение | `docker compose build app` |
| Перезапустить приложение | `docker compose restart app` |
| Выполнить команду | `docker compose exec app <command>` |
| Запустить одноразовый контейнер | `docker compose run --rm migrate <args>` |
| Остановить и удалить контейнеры | `docker compose down` |
| Также удалить данные БД | `docker compose down -v` |

---

## 23. Типичные ошибки Dockerfile

### В runtime-образ копируется весь проект

Плохо:

```dockerfile
COPY . .
```

в финальном stage. Так в образ могут попасть исходники, `.env` и лишние файлы.

Правильно: в runtime-stage копируется только бинарник из build-stage.

### Используется один тяжёлый stage

Если production-контейнер запускается из `golang:1.22`, внутри остаётся компилятор и весь toolchain. Используйте multi-stage build.

### Зависимости скачиваются после копирования всего проекта

Так кэш инвалидируется после любого изменения исходного кода. Сначала копируйте `go.mod` и `go.sum`.

### Приложение запускается от root

Добавьте отдельного пользователя и инструкцию `USER`.

### Используется shell form ENTRYPOINT

Shell может стать PID 1 и усложнить доставку сигналов до Go-процесса. Используйте JSON/exec form.

### Healthcheck использует отсутствующую команду

Если в runtime-image нет `curl`, проверка с `curl` всегда будет падать. В примере Alpine используется доступный `wget`.

### Архитектура компьютера зафиксирована вручную

Не устанавливайте `GOARCH=amd64` без причины. BuildKit передаёт `TARGETOS` и `TARGETARCH`, что позволяет собирать образ на разных платформах.

---

## 24. Типичные ошибки Docker Compose

### В `DATABASE_URL` указан `localhost`

Из `app` нужно обращаться к `db:5432`.

### Используется только короткий `depends_on`

Контейнер PostgreSQL может быть создан, но ещё не готов принимать запросы. Нужны healthcheck и `condition: service_healthy`.

### Приложение стартует до миграций

Добавьте одноразовый сервис `migrate` и условие `service_completed_successfully`.

### Миграции запускает каждый экземпляр приложения

При масштабировании несколько контейнеров могут одновременно пытаться менять схему. Для учебного Compose используйте отдельный одноразовый migration service.

### PostgreSQL не имеет volume

Данные исчезают после пересоздания контейнера. Подключите named volume.

### В Compose записан настоящий пароль

Используйте подстановку из локального `.env`. В репозитории хранится только `.env.example`.

### Исходный код примонтирован поверх `/app`

Bind mount может скрыть бинарник, скопированный в image. Для итогового запуска не монтируйте весь проект в runtime-контейнер.

### `down -v` используется как обычная остановка

Флаг `-v` удаляет volume PostgreSQL. Для обычной остановки используйте `docker compose down`.

### `stop_grace_period` меньше внутреннего shutdown timeout

Docker может отправить `SIGKILL` до завершения graceful shutdown. Внешний период должен быть немного больше внутреннего.

---

## 25. Критерии готовности Dockerfile

Задание по Dockerfile можно считать выполненным, если:

- [ ] `docker build --target runtime -t go-orders:local .` завершается успешно;
- [ ] используется multi-stage build;
- [ ] тесты запускаются на этапе сборки;
- [ ] в runtime-image нет Go toolchain и исходного кода;
- [ ] приложение запускается через exec form `ENTRYPOINT`;
- [ ] контейнер работает от непривилегированного пользователя;
- [ ] существует `.dockerignore`;
- [ ] `.env` и `.git` не попадают в build context;
- [ ] секреты отсутствуют в Dockerfile и слоях image;
- [ ] healthcheck проверяет `/health`;
- [ ] `SIGTERM` доходит до приложения и запускает graceful shutdown;
- [ ] студент может объяснить каждый stage Dockerfile.

---

## 26. Критерии готовности Docker Compose

Задание по Docker Compose можно считать выполненным, если:

- [ ] `docker compose config` завершается успешно;
- [ ] `docker compose up --build` запускает всё окружение;
- [ ] PostgreSQL имеет healthcheck;
- [ ] приложение ждёт healthy-состояния PostgreSQL;
- [ ] миграции выполняются отдельным одноразовым контейнером;
- [ ] приложение стартует только после успешных миграций;
- [ ] приложение подключается к БД по hostname `db`;
- [ ] PostgreSQL использует named volume;
- [ ] данные сохраняются после `docker compose down` и повторного `up`;
- [ ] REST API и Swagger доступны с хоста;
- [ ] при наличии gRPC опубликован отдельный порт;
- [ ] настройки передаются через переменные окружения;
- [ ] реальные пароли и JWT-секреты отсутствуют в Git;
- [ ] `stop_grace_period` согласован с graceful shutdown приложения;
- [ ] README содержит команды запуска, остановки, миграций и просмотра логов;
- [ ] студент может объяснить порядок `db → migrate → app`.

---

## 27. Вопросы для самопроверки

1. Чем image отличается от container?
2. Для чего нужен multi-stage build?
3. Почему `go.mod` и `go.sum` копируются раньше исходного кода?
4. Что делает `.dockerignore`?
5. Почему приложение не должно запускаться от root?
6. Чем `EXPOSE` отличается от `ports`?
7. Почему `localhost` не подходит для связи `app → db`?
8. Что сохраняет named volume?
9. Почему короткого `depends_on` недостаточно для PostgreSQL?
10. Чем `service_healthy` отличается от `service_completed_successfully`?
11. Почему миграции удобно выполнять отдельным контейнером?
12. Что произойдёт при `docker compose down -v`?
13. Как Docker останавливает контейнер?
14. Зачем `stop_grace_period` должен быть больше `SHUTDOWN_TIMEOUT`?
15. Почему локальный `.env` нельзя коммитить?
16. Почему build args не подходят для передачи runtime-секретов?

---

## 28. Полезные материалы

- [Docker: руководство для Go](https://docs.docker.com/guides/golang/)
- [Multi-stage builds](https://docs.docker.com/build/building/multi-stage/)
- [Описание сервисов Docker Compose](https://docs.docker.com/reference/compose-file/services/)
- [Порядок запуска сервисов и `depends_on`](https://docs.docker.com/reference/compose-file/services/#depends_on)
- [Переменные окружения в Docker Compose](https://docs.docker.com/compose/how-tos/environment-variables/)
- [Настройка переменных внутри контейнеров](https://docs.docker.com/compose/how-tos/environment-variables/set-environment-variables/)
- [Официальный образ PostgreSQL](https://hub.docker.com/_/postgres)
