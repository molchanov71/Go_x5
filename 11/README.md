# Пользователи и задачи — REST API на Go

Учебный сервис хранит пользователей и их задачи в PostgreSQL. У пользователя может быть несколько задач. Задачу можно создать, прочитать, отметить выполненной, снова открыть или удалить.

## Запуск на Linux

Нужны Go 1.22 или новее, Docker с Compose v2 и запущенный Docker Engine. Для примеров запросов нужны `curl` и `jq`. Все команды ниже выполняются из каталога `11`.

### 1. Поднять PostgreSQL и проверить подключение

Из корня репозитория:

```bash
cd 11
docker compose up -d --wait
docker compose ps
docker compose exec -T postgres psql -U postgres -d lesson14 -Atc 'SELECT current_database();'
```

У сервиса `postgres` должен быть статус `healthy`, а SQL-запрос должен вернуть `lesson14`. [Compose](./docker-compose.yml) запускает PostgreSQL 16 на локальном порту 55414. База хранится в именованном томе.

### 2. Применить миграции и запустить API

```bash
go run ./cmd/migrate -up
go run ./cmd/migrate -status
go run ./cmd/api
```

В статусе должны быть даты применения обеих миграций: [users](./migrations/00001_create_users.sql) и [tasks](./migrations/00002_create_tasks.sql). API не применяет миграции при старте.

Оставьте сервер работающим. Откройте [Swagger UI](http://127.0.0.1:8080/swagger/index.html) или [спецификацию JSON](http://127.0.0.1:8080/swagger/doc.json). В Swagger можно выбрать операцию и нажать **Try it out → Execute**.

## Примеры запросов

Во втором терминале выполните блоки по порядку. Команды сохраняют ID из ответов в переменные, поэтому не требуют пустой базы.

### Создать пользователя и прочитать его

```bash
API='http://127.0.0.1:8080'
EMAIL="demo-$(date +%s%N)@example.org"

USER_ID=$(curl -fsS -X POST "$API/users" \
  -H 'Content-Type: application/json' \
  -d "{\"email\":\"$EMAIL\",\"name\":\"Анна\"}" | jq -er '.id')

curl -fsS "$API/users/$USER_ID" | jq
curl -fsS "$API/users?limit=10" | jq
```

### Создать задачу, получить её и список задач владельца

```bash
TASK_ID=$(curl -fsS -X POST "$API/tasks" \
  -H 'Content-Type: application/json' \
  -d "{\"user_id\":$USER_ID,\"title\":\"Проверить заказ\"}" | jq -er '.id')

curl -fsS "$API/tasks/$TASK_ID" | jq
curl -fsS "$API/tasks?user_id=$USER_ID&limit=10" | jq
```

### Отметить задачу выполненной и проверить сохранение данных

```bash
curl -fsS -X PATCH "$API/tasks/$TASK_ID" \
  -H 'Content-Type: application/json' \
  -d '{"done":true}' | jq
```

В первом терминале остановите API через **Ctrl+C** и снова запустите `go run ./cmd/api`. Второй терминал оставьте открытым, чтобы сохранить переменные. После перезапуска выполните в нём:

```bash
curl -fsS "$API/users/$USER_ID" | jq
curl -fsS "$API/tasks/$TASK_ID" | jq
```

Должны вернуться тот же пользователь и та же задача с `"done": true`. Чтобы снова открыть задачу, отправьте PATCH с `{"done":false}`.

### Удалить задачу

```bash
curl -i -X DELETE "$API/tasks/$TASK_ID"
curl -i "$API/tasks/$TASK_ID"
```

Первый запрос вернёт `204 No Content` без тела, второй — `404 Not Found`. Пользователь останется в базе.

## Контракт API

| Метод и путь | Параметры или тело JSON | Успех |
|---|---|---|
| `POST /users` | `email` и `name` — непустые строки | 201, пользователь |
| `GET /users/{id}` | ID пользователя | 200, пользователь |
| `GET /users` | Необязательный `limit` | 200, массив |
| `POST /tasks` | `user_id` и непустой `title` до 64 символов | 201, задача |
| `GET /tasks/{id}` | ID задачи | 200, задача |
| `GET /tasks` | Обязательный `user_id`, необязательный `limit` | 200, массив |
| `PATCH /tasks/{id}` | Обязательное поле `done`: `true` или `false` | 200, изменённая задача |
| `DELETE /tasks/{id}` | ID задачи | 204, без тела |

ID — положительные целые числа. Списки отсортированы по возрастанию ID. Если записей нет, ответ — `[]`. Допустимый `limit` — от 1 до 100; при отсутствии или некорректном значении используется 50.

**Ошибки:** `400` — некорректный ID, JSON или отсутствующее обязательное поле; `404` — пользователь или задача не найдены по ID; `409` — email уже занят; `422` — при создании задачи указан несуществующий владелец; `500` — внутренняя ошибка.

## Тесты

Запущенный HTTP-сервер не нужен. Нужна учебная PostgreSQL с правами на создание схем. Из каталога `11`:

```bash
export TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:55414/lesson14?sslmode=disable'
go test -race -v -count=1 -timeout 60s ./...
```

Без `TEST_DATABASE_URL` интеграционные тесты пропускаются (`SKIP`). [Подготовка БД](./internal/testdb/testdb.go) создаёт отдельную схему `lesson14_test_*`, задаёт её через `search_path`, применяет миграции и удаляет схему после теста. Не используйте рабочую базу.

- [Тесты хранилища](./store_test.go) проверяют операции с пользователями и задачами, конкурентную запись одинакового email, отмену контекста, ограничения БД, откат миграции и сохранение данных после повторного открытия хранилища.
- [Тесты HTTP](./cmd/api/main_test.go) проверяют маршруты задач, коды ответов, валидацию, лимиты и доступность Swagger.

