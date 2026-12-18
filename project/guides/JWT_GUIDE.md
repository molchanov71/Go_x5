# JWT-авторизация в сервисе заказов

## Дополнительный материал к итоговому проекту

Этот материал поможет выполнить задание со звёздочкой: добавить минимальную JWT-авторизацию в существующий HTTP REST API на Go.

После выполнения задания сервис должен:

1. Принимать логин и пароль через `POST /api/v1/auth/login`.
2. Возвращать подписанный JWT при корректных данных.
3. Ожидать заголовок `Authorization: Bearer <token>` для эндпоинтов `/api/v1/orders`.
4. Проверять подпись и срок действия токена.
5. Возвращать `401 Unauthorized`, если токен отсутствует, повреждён или просрочен.
6. Хранить пароль только в виде хеша, а JWT-секрет — вне исходного кода.

Роли, регистрация, refresh-токены и разграничение заказов по владельцам в минимальной реализации не требуются.

---

## 1. Что такое аутентификация и авторизация

Эти понятия связаны, но отвечают на разные вопросы.

| Понятие | Вопрос | Пример |
|---|---|---|
| Аутентификация | Кто отправил запрос? | Пользователь подтвердил логин и пароль |
| Авторизация | Что этому пользователю разрешено? | Только аутентифицированный пользователь может работать с заказами |

В этом задании реализуется:

- аутентификация по логину и паролю при получении токена;
- простая авторизация по правилу «есть валидный токен — доступ разрешён».

Полноценная ролевая модель не нужна.

---

## 2. Как работает JWT

JWT — это строка из трёх частей, разделённых точками:

```text
header.payload.signature
```

Например:

```text
eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.
eyJzdWIiOiJzdHVkZW50IiwiZXhwIjoxNzAwMDAwMDAwfQ.
signature
```

Состав токена:

- `header` содержит тип токена и алгоритм подписи;
- `payload` содержит claims — данные о пользователе и сроке действия;
- `signature` позволяет проверить, что header и payload не были изменены.

### Важно: JWT не шифрует payload

Первые две части токена кодируются в Base64URL, но не шифруются. Их может прочитать любой человек, получивший токен.

Поэтому внутрь JWT нельзя помещать:

- пароль;
- JWT-секрет;
- банковские данные;
- другие чувствительные сведения.

Для учебного проекта достаточно хранить в токене идентификатор пользователя или логин.

### Claims, которые используются в примере

| Claim | Назначение |
|---|---|
| `sub` | Идентификатор субъекта — в примере логин пользователя |
| `iss` | Кто выпустил токен |
| `iat` | Когда токен был выпущен |
| `exp` | Когда токен перестаёт действовать |

### Алгоритм HS256

В примере используется `HS256`: один секрет применяется и для выпуска, и для проверки токена.

Это подходит для одного учебного сервиса. Секрет должен:

- быть достаточно длинным и случайным;
- передаваться через переменную окружения;
- не находиться в исходном коде, `.env.example` или Git.

---

## 3. Полный сценарий запроса

```text
Клиент
  │
  │ POST /api/v1/auth/login
  │ {"login":"student","password":"..."}
  ▼
Login handler
  │ проверяет bcrypt-хеш пароля
  ▼
JWT manager
  │ выпускает подписанный токен с exp
  ▼
Клиент получает access_token
  │
  │ GET /api/v1/orders
  │ Authorization: Bearer <token>
  ▼
JWT middleware
  │ извлекает и проверяет токен
  ├── ошибка → 401 Unauthorized
  └── успех → следующий HTTP-обработчик
```

JWT middleware выполняется до обработчика заказа. Поэтому handler, service и repository не должны самостоятельно разбирать заголовок `Authorization`.

---

## 4. Зависимости

В корне проекта выполните:

```bash
go get github.com/golang-jwt/jwt/v5
go get golang.org/x/crypto/bcrypt
go mod tidy
```

В примерах используется:

- `github.com/golang-jwt/jwt/v5` — выпуск и проверка JWT;
- `golang.org/x/crypto/bcrypt` — проверка хеша пароля;
- `github.com/go-chi/chi/v5` — маршрутизация, уже используемая в проекте.

Если преподаватель выдал проект с зафиксированными версиями зависимостей, используйте версии из учебного репозитория.

---

## 5. Рекомендуемая структура

Структура проекта может отличаться. Один из вариантов:

```text
internal/
  auth/
    jwt.go
    middleware.go
    login.go
    jwt_test.go
    middleware_test.go
  handler/
    router.go
cmd/
  hash-password/
    main.go
```

Не размещайте всю реализацию в `main.go`.

---

## 6. Конфигурация

Добавьте в `.env.example` только названия и безопасные примеры значений:

```dotenv
JWT_SECRET=replace-with-a-random-secret-at-least-32-bytes
JWT_TTL=15m
AUTH_LOGIN=student
AUTH_PASSWORD_HASH=replace-with-bcrypt-hash
```

Настоящий `.env` должен находиться в `.gitignore`.

Случайный секрет можно создать командой:

```bash
openssl rand -base64 32
```

Не используйте в рабочем коде такие значения:

```go
const jwtSecret = "secret"
const password = "admin"
```

---

## 7. Создание bcrypt-хеша учебного пароля

Пароль нельзя хранить в открытом виде. Для создания хеша добавьте небольшую служебную команду.

Файл `cmd/hash-password/main.go`:

```go
package main

import (
	"fmt"
	"log"
	"os"

	"golang.org/x/crypto/bcrypt"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./cmd/hash-password <password>")
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(os.Args[1]),
		bcrypt.DefaultCost,
	)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(string(hash))
}
```

Запуск:

```bash
go run ./cmd/hash-password my-training-password
```

Полученную строку сохраните в локальной переменной `AUTH_PASSWORD_HASH`.

Хеш не позволяет восстановить пароль. При входе `bcrypt.CompareHashAndPassword` хеширует полученный пароль и проверяет соответствие.

---

## 8. Выпуск и проверка JWT

Файл `internal/auth/jwt.go`:

```go
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var ErrInvalidToken = errors.New("invalid token")

type Manager struct {
	secret []byte
	ttl    time.Duration
	issuer string
	now    func() time.Time
}

func NewManager(secret string, ttl time.Duration, issuer string) (*Manager, error) {
	if len(secret) < 32 {
		return nil, errors.New("JWT secret must contain at least 32 bytes")
	}
	if ttl <= 0 {
		return nil, errors.New("JWT TTL must be positive")
	}
	if issuer == "" {
		return nil, errors.New("JWT issuer must not be empty")
	}

	return &Manager{
		secret: []byte(secret),
		ttl:    ttl,
		issuer: issuer,
		now:    time.Now,
	}, nil
}

func (m *Manager) Issue(subject string) (string, error) {
	if subject == "" {
		return "", errors.New("token subject must not be empty")
	}

	now := m.now()
	claims := jwt.RegisteredClaims{
		Subject:   subject,
		Issuer:    m.issuer,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign JWT: %w", err)
	}

	return signed, nil
}

func (m *Manager) Parse(tokenString string) (*jwt.RegisteredClaims, error) {
	claims := &jwt.RegisteredClaims{}

	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil || !token.Valid || claims.Subject == "" {
		return nil, ErrInvalidToken
	}

	return claims, nil
}
```

### Почему проверяется алгоритм

Нельзя доверять значению `alg`, которое пришло внутри самого токена. Приложение должно явно разрешать только тот алгоритм, который использует при выпуске токена.

В примере это сделано дважды для наглядности:

- через `jwt.WithValidMethods`;
- через проверку `token.Method` в функции получения ключа.

### Почему используется `RegisteredClaims`

Библиотека умеет валидировать стандартные claims, в частности `exp` и `iss`. Не нужно вручную сравнивать Unix timestamp со временем сервера.

---

## 9. Login handler

Файл `internal/auth/login.go`:

```go
package auth

import (
	"encoding/json"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

type LoginHandler struct {
	login        string
	passwordHash []byte
	tokens       *Manager
}

func NewLoginHandler(login, passwordHash string, tokens *Manager) *LoginHandler {
	return &LoginHandler{
		login:        login,
		passwordHash: []byte(passwordHash),
		tokens:       tokens,
	}
}

type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type loginResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (h *LoginHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req loginRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid request"})
		return
	}

	passwordOK := bcrypt.CompareHashAndPassword(
		h.passwordHash,
		[]byte(req.Password),
	) == nil
	loginOK := strings.TrimSpace(req.Login) == h.login

	if !loginOK || !passwordOK {
		// Не сообщаем отдельно, что именно неверно: логин или пароль.
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "invalid credentials"})
		return
	}

	token, err := h.tokens.Issue(h.login)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, loginResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int64(h.tokens.ttl.Seconds()),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
```

Если в проекте уже существует общая функция формирования JSON-ответов и ошибок, используйте её вместо `writeJSON`. Формат ошибок авторизации должен совпадать с остальным API.

### Почему неправильный логин и неправильный пароль дают один ответ

Ответы вида `user not found` позволяют перебирать существующие логины. Для обоих случаев возвращается одинаковый статус и одинаковое сообщение:

```http
401 Unauthorized
```

---

## 10. JWT middleware

Файл `internal/auth/middleware.go`:

```go
package auth

import (
	"context"
	"net/http"
	"strings"
)

type contextKey string

const subjectContextKey contextKey = "auth.subject"

func Middleware(tokens *Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenString, ok := bearerToken(r.Header.Get("Authorization"))
			if !ok {
				writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
				return
			}

			claims, err := tokens.Parse(tokenString)
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "unauthorized"})
				return
			}

			ctx := context.WithValue(r.Context(), subjectContextKey, claims.Subject)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	if parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func SubjectFromContext(ctx context.Context) (string, bool) {
	subject, ok := ctx.Value(subjectContextKey).(string)
	return subject, ok && subject != ""
}
```

### Допустимо ли использовать `context.WithValue`

Да, для данных запроса, которые добавляет middleware: request ID, trace ID или идентификатор аутентифицированного пользователя.

Не следует передавать через context обычные рабочие параметры, например стоимость заказа, лимит или строку подключения к БД.

Для ключа context используется собственный непубличный тип. Это снижает риск совпадения с ключом другого пакета.

---

## 11. Подключение к маршрутам chi

Login и Swagger остаются публичными. Middleware подключается только к группе заказов.

Фрагмент `internal/handler/router.go`:

```go
func NewRouter(
	service OrderService,
	logger *slog.Logger,
	loginHandler http.Handler,
	authMiddleware func(http.Handler) http.Handler,
) http.Handler {
	router := chi.NewRouter()

	router.Get("/health", healthHandler)
	router.Post("/api/v1/auth/login", loginHandler.ServeHTTP)

	// Подключение Swagger зависит от структуры проекта.
	// Оно выполняется вне защищённой группы.

	h := NewHandler(service, logger)

	router.Route("/api/v1/orders", func(r chi.Router) {
		r.Use(authMiddleware)

		r.Post("/", h.createOrder)
		r.Get("/", h.listOrders)
		r.Get("/{id}", h.getOrder)
		r.Patch("/{id}/status", h.updateStatus)
		r.Get("/{id}/history", h.getHistory)
	})

	return router
}
```

Если текущая функция `NewRouter` имеет другую сигнатуру, адаптируйте пример, не переписывая архитектуру проекта целиком.

### Где создавать зависимости

В точке сборки приложения, обычно в `main.go`:

```go
jwtTTL, err := time.ParseDuration(os.Getenv("JWT_TTL"))
if err != nil {
	log.Fatal("invalid JWT_TTL")
}

tokens, err := auth.NewManager(
	os.Getenv("JWT_SECRET"),
	jwtTTL,
	"order-service",
)
if err != nil {
	log.Fatal(err)
}

loginHandler := auth.NewLoginHandler(
	os.Getenv("AUTH_LOGIN"),
	os.Getenv("AUTH_PASSWORD_HASH"),
	tokens,
)

router := handler.NewRouter(
	orderService,
	logger,
	loginHandler,
	auth.Middleware(tokens),
)
```

В реальном проекте чтение переменных окружения лучше вынести в общий пакет конфигурации и проверить обязательные значения при запуске.

---

## 12. Проверка через curl

### 12.1. Запрос без токена

```bash
curl -i http://localhost:8080/api/v1/orders
```

Ожидаемый результат:

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"error":"unauthorized"}
```

### 12.2. Получение токена

```bash
curl -i \
  -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"login":"student","password":"my-training-password"}'
```

Пример ответа:

```json
{
  "access_token": "eyJ...",
  "token_type": "Bearer",
  "expires_in": 900
}
```

### 12.3. Запрос с токеном

Подставьте полученное значение `access_token`:

```bash
curl -i http://localhost:8080/api/v1/orders \
  -H 'Authorization: Bearer eyJ...'
```

Ожидается обычный ответ эндпоинта заказов, а не `401 Unauthorized`.

### 12.4. Повреждённый токен

Измените один символ токена и повторите запрос. Ожидаемый результат:

```http
HTTP/1.1 401 Unauthorized
```

Подпись перестанет совпадать, поэтому middleware должен отклонить токен.

---

## 13. Тестирование JWT manager

Файл `internal/auth/jwt_test.go`:

```go
package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManagerIssueAndParse(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	manager, err := NewManager(
		"01234567890123456789012345678901",
		15*time.Minute,
		"order-service",
	)
	require.NoError(t, err)
	manager.now = func() time.Time { return now }

	token, err := manager.Issue("student")
	require.NoError(t, err)

	claims, err := manager.Parse(token)
	require.NoError(t, err)
	require.Equal(t, "student", claims.Subject)
	require.Equal(t, "order-service", claims.Issuer)
}

func TestManagerRejectsExpiredToken(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	manager, err := NewManager(
		"01234567890123456789012345678901",
		15*time.Minute,
		"order-service",
	)
	require.NoError(t, err)
	manager.now = func() time.Time { return now }

	token, err := manager.Issue("student")
	require.NoError(t, err)

	manager.now = func() time.Time { return now.Add(16 * time.Minute) }

	_, err = manager.Parse(token)
	require.ErrorIs(t, err, ErrInvalidToken)
}

func TestManagerRejectsTokenSignedWithAnotherSecret(t *testing.T) {
	first, err := NewManager(
		"11111111111111111111111111111111",
		15*time.Minute,
		"order-service",
	)
	require.NoError(t, err)

	second, err := NewManager(
		"22222222222222222222222222222222",
		15*time.Minute,
		"order-service",
	)
	require.NoError(t, err)

	token, err := first.Issue("student")
	require.NoError(t, err)

	_, err = second.Parse(token)
	require.True(t, errors.Is(err, ErrInvalidToken))
}
```

---

## 14. Тестирование middleware

Файл `internal/auth/middleware_test.go`:

```go
package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMiddlewareRejectsRequestWithoutToken(t *testing.T) {
	manager := newTestManager(t)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := Middleware(manager)(next)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusUnauthorized, response.Code)
}

func TestMiddlewarePassesValidTokenAndSubject(t *testing.T) {
	manager := newTestManager(t)
	token, err := manager.Issue("student")
	require.NoError(t, err)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		subject, ok := SubjectFromContext(r.Context())
		require.True(t, ok)
		require.Equal(t, "student", subject)
		w.WriteHeader(http.StatusNoContent)
	})

	handler := Middleware(manager)(next)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusNoContent, response.Code)
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()

	manager, err := NewManager(
		"01234567890123456789012345678901",
		15*time.Minute,
		"order-service",
	)
	require.NoError(t, err)
	return manager
}
```

Обязательный минимальный набор проверок:

- запрос без токена получает `401`;
- запрос с валидным токеном достигает следующего handler;
- изменённый токен получает `401`;
- просроченный токен получает `401`;
- неверный логин или пароль получает `401`;
- валидные учётные данные позволяют получить токен.

После реализации запустите:

```bash
go test ./...
go test -race ./...
go vet ./...
```

---

## 15. Обновление OpenAPI/Swagger

Добавьте схему безопасности:

```yaml
components:
  securitySchemes:
    bearerAuth:
      type: http
      scheme: bearer
      bearerFormat: JWT
```

Для защищённых операций укажите:

```yaml
security:
  - bearerAuth: []
```

Опишите login endpoint:

```yaml
/api/v1/auth/login:
  post:
    summary: Получение JWT
    requestBody:
      required: true
      content:
        application/json:
          schema:
            type: object
            required: [login, password]
            properties:
              login:
                type: string
              password:
                type: string
                format: password
    responses:
      "200":
        description: Токен успешно выпущен
      "400":
        description: Некорректное тело запроса
      "401":
        description: Неверный логин или пароль
```

Не добавляйте глобальное `security`, если хотите оставить `/health`, Swagger и login публичными. Либо явно переопределите для них безопасность пустым массивом.

---

## 16. Что добавить в README

README итогового проекта должен объяснять:

1. Какие эндпоинты защищены.
2. Какие переменные окружения нужны.
3. Как создать bcrypt-хеш учебного пароля.
4. Как получить JWT.
5. Как отправить запрос с Bearer-токеном.
6. Какой срок действия установлен для токена.
7. Как запустить тесты авторизации.

Не публикуйте в README настоящий пароль или JWT-секрет.

---

## 17. Типичные ошибки

### Секрет находится в коде

Плохо:

```go
token.SignedString([]byte("my-secret"))
```

Правильно: секрет считывается из обязательной переменной окружения, а приложение отказывается запускаться без неё.

### Проверяется payload, но не подпись

Нельзя использовать `ParseUnverified` для авторизации. Этот метод извлекает claims без доказательства подлинности токена.

### Не проверяется алгоритм подписи

Приложение должно принимать только ожидаемый алгоритм, в нашем случае `HS256`.

### Токен не имеет срока действия

JWT без `exp` может оставаться действительным неограниченно долго. В примере наличие `exp` обязательно.

### Пароль хранится открытым текстом

Даже для учебного пользователя храните bcrypt-хеш, а не исходный пароль.

### Middleware защищает login

Если `/api/v1/auth/login` находится внутри защищённой группы, получить первый токен невозможно. Login должен оставаться публичным.

### В лог записывается токен или пароль

Не логируйте:

- пароль;
- полный JWT;
- заголовок `Authorization`;
- JWT-секрет.

Можно логировать факт отказа, путь запроса, request ID и subject уже проверенного токена.

### Любая ошибка возвращает `403`

Для отсутствующего или невалидного токена используется:

```http
401 Unauthorized
```

`403 Forbidden` означает, что пользователь распознан, но не имеет права выполнить конкретное действие. Ролей в минимальном задании нет, поэтому `403` обычно не требуется.

---

## 18. Критерии готовности

Задание можно считать выполненным, если:

- [ ] существует `POST /api/v1/auth/login`;
- [ ] пароль хранится только в виде bcrypt-хеша;
- [ ] при корректных данных возвращается подписанный JWT;
- [ ] все `/api/v1/orders` защищены middleware;
- [ ] `/health`, login и Swagger остаются публичными;
- [ ] проверяются подпись, алгоритм, issuer и срок действия токена;
- [ ] отсутствующий, повреждённый и просроченный токен приводят к `401`;
- [ ] ошибки имеют единый JSON-формат сервиса;
- [ ] JWT-секрет считывается из конфигурации и отсутствует в Git;
- [ ] Swagger описывает Bearer-аутентификацию;
- [ ] реализованы тесты положительного и отрицательных сценариев;
- [ ] студент может объяснить путь токена от login до защищённого handler.

---

## 19. Вопросы для самопроверки

1. Чем аутентификация отличается от авторизации?
2. Почему payload JWT нельзя считать зашифрованным?
3. Что произойдёт, если изменить один символ payload?
4. Для чего нужен claim `exp`?
5. Почему сервер проверяет конкретный алгоритм подписи?
6. Почему JWT-секрет нельзя хранить в репозитории?
7. Почему login endpoint нельзя помещать под JWT middleware?
8. Чем `401 Unauthorized` отличается от `403 Forbidden`?
9. Почему пароль сравнивается через bcrypt, а не обычным сравнением строк?
10. Какие данные допустимо передавать через request context?

---

## 20. Полезные материалы

- [Документация `golang-jwt/jwt/v5`](https://pkg.go.dev/github.com/golang-jwt/jwt/v5)
- [Документация `bcrypt`](https://pkg.go.dev/golang.org/x/crypto/bcrypt)
- [Документация роутера chi](https://go-chi.io/)
- [RFC 7519: JSON Web Token](https://www.rfc-editor.org/rfc/rfc7519)

