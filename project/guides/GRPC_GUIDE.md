# gRPC в сервисе заказов

## Дополнительный материал к итоговому проекту

Этот материал поможет выполнить задание со звёздочкой: добавить gRPC-интерфейс в существующий backend-сервис заказов на Go.

В минимальной реализации приложение должно:

1. Сохранить обязательный HTTP REST API.
2. Дополнительно запустить gRPC-сервер на отдельном порту.
3. Описать контракт в `.proto`-файле.
4. Реализовать gRPC-методы получения заказа и истории статусов.
5. Вызывать из gRPC-обработчиков существующий слой бизнес-логики.
6. Передавать `context.Context` до PostgreSQL.
7. Преобразовывать предметные ошибки в gRPC status codes.
8. Реализовать минимальный gRPC-клиент и тесты.

REST остаётся обязательным интерфейсом проекта. gRPC не заменяет REST и не требует переписывать бизнес-логику.

---

## 1. Что такое gRPC

gRPC — это механизм удалённого вызова процедур. Клиент вызывает метод удалённого сервиса почти так же, как обычную функцию, а gRPC выполняет сетевое взаимодействие.

Контракт сервиса описывается с помощью Protocol Buffers:

```proto
service OrderService {
  rpc GetOrder(GetOrderRequest) returns (GetOrderResponse);
}
```

На основе `.proto`-контракта генерируются:

- Go-типы запросов и ответов;
- интерфейс gRPC-сервера;
- клиент, который умеет вызывать удалённые методы;
- код сериализации Protocol Buffers.

Студент пишет контракт и реализацию бизнес-вызова, но не пишет сетевой протокол вручную.

---

## 2. REST и gRPC решают похожие задачи по-разному

| Характеристика | HTTP REST API | gRPC |
|---|---|---|
| Описание операции | HTTP-метод и URL | RPC-метод в `.proto` |
| Формат данных | Обычно JSON | Protocol Buffers |
| Транспорт | HTTP | Обычно HTTP/2 |
| Контракт | OpenAPI/Swagger | `.proto` |
| Клиентский код | Часто пишется вручную или генерируется | Генерируется из `.proto` |
| Ошибки | HTTP status codes | gRPC status codes |
| Типичный сценарий | Публичный API, браузеры, внешние клиенты | Взаимодействие внутренних сервисов |

В итоговом проекте оба транспорта используют один и тот же application/service layer:

```text
HTTP handler ─┐
              ├── OrderService ── Repository ── PostgreSQL
gRPC server ──┘
```

В HTTP- и gRPC-слоях находятся только транспортные задачи:

- разбор входных данных;
- преобразование DTO;
- вызов бизнес-сервиса;
- преобразование ошибок;
- формирование ответа.

Правила переходов статусов и работа с PostgreSQL не должны дублироваться внутри gRPC-сервера.

---

## 3. Что реализуем в учебном варианте

Минимальный контракт содержит два unary RPC-метода:

| RPC | Назначение |
|---|---|
| `GetOrder` | Получить заказ по идентификатору |
| `GetOrderHistory` | Получить историю изменения статусов |

Unary RPC означает один запрос и один ответ:

```text
client ── one request ──> server
client <── one response ─ server
```

Streaming в этом задании не требуется.

Приложение будет слушать два порта:

```text
:8080 — HTTP REST API
:9090 — gRPC API
```

---

## 4. Инструменты и зависимости

Для генерации кода нужны:

1. Компилятор Protocol Buffers — `protoc`.
2. Плагин генерации protobuf-типов — `protoc-gen-go`.
3. Плагин генерации gRPC-кода — `protoc-gen-go-grpc`.

Проверьте установку `protoc`:

```bash
protoc --version
```

Установите Go-плагины:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.35.2
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
```

Убедитесь, что каталог с Go-командами находится в `PATH`:

```bash
export PATH="$PATH:$(go env GOPATH)/bin"
```

Добавьте runtime-зависимости в проект:

```bash
go get google.golang.org/grpc@v1.67.1
go get google.golang.org/protobuf@v1.35.2
go mod tidy
```

Эти версии совместимы с Go 1.22. Если преподаватель выдал репозиторий с другими зафиксированными версиями, используйте версии учебного проекта.

Не используйте `@latest` без проверки требований к версии Go: новые версии генераторов могут требовать более новую версию языка.

После установки проверьте:

```bash
protoc-gen-go --version
protoc-gen-go-grpc --version
```

---

## 5. Рекомендуемая структура проекта

```text
proto/
  orders/v1/
    orders.proto
gen/
  orders/v1/
    orders.pb.go
    orders_grpc.pb.go
internal/
  grpcapi/
    server.go
    mapper.go
    errors.go
    server_test.go
cmd/
  server/
    main.go
  grpc-client/
    main.go
```

Названия директорий могут отличаться. Важно разделять:

- собственный код;
- `.proto`-контракты;
- сгенерированный код.

Файлы `*.pb.go` и `*_grpc.pb.go` не редактируются вручную. Изменения вносятся в `.proto`, после чего код генерируется заново.

Для учебного проекта сгенерированные Go-файлы рекомендуется хранить в Git, чтобы проверяющий мог собрать проект без установки `protoc`.

---

## 6. Описание proto-контракта

Создайте `proto/orders/v1/orders.proto`:

```proto
syntax = "proto3";

package orders.v1;

option go_package = "example.com/order-service/gen/orders/v1;ordersv1";

import "google/protobuf/timestamp.proto";

service OrderService {
  rpc GetOrder(GetOrderRequest) returns (GetOrderResponse);
  rpc GetOrderHistory(GetOrderHistoryRequest) returns (GetOrderHistoryResponse);
}

message GetOrderRequest {
  int64 id = 1;
}

message GetOrderResponse {
  Order order = 1;
}

message GetOrderHistoryRequest {
  int64 id = 1;
}

message GetOrderHistoryResponse {
  repeated StatusChange history = 1;
}

message Order {
  int64 id = 1;
  repeated Item items = 2;
  int64 total_price = 3;
  OrderStatus status = 4;
  google.protobuf.Timestamp created_at = 5;
}

message Item {
  string name = 1;
  int64 quantity = 2;
  int64 price = 3;
}

message StatusChange {
  OrderStatus status = 1;
  google.protobuf.Timestamp changed_at = 2;
}

enum OrderStatus {
  ORDER_STATUS_UNSPECIFIED = 0;
  ORDER_STATUS_NEW = 1;
  ORDER_STATUS_PROCESSING = 2;
  ORDER_STATUS_COMPLETED = 3;
  ORDER_STATUS_CANCELLED = 4;
}
```

Если имя модуля в вашем `go.mod` отличается от `example.com/order-service`, замените значение `go_package` на путь своего модуля:

```proto
option go_package = "<ваш-модуль>/gen/orders/v1;ordersv1";
```

### `package` и `go_package`

Они выполняют разные задачи:

- `package orders.v1` задаёт пространство имён Protocol Buffers;
- `go_package` задаёт путь импорта сгенерированного Go-пакета.

### Почему у полей есть номера

В записи:

```proto
int64 id = 1;
```

`1` — это номер поля в бинарном протоколе, а не значение по умолчанию.

После публикации контракта:

- нельзя менять смысл существующего номера;
- нельзя назначать один номер двум полям;
- удалённый номер нельзя использовать для нового поля;
- новые поля добавляются с новыми номерами.

Если поле удалено, его номер и имя лучше зарезервировать:

```proto
message Example {
  reserved 2;
  reserved "old_field";

  int64 id = 1;
  string new_field = 3;
}
```

### Почему enum начинается с `UNSPECIFIED = 0`

В proto3 нулевое значение является значением по умолчанию. Отдельный `UNSPECIFIED` позволяет отличить отсутствие корректного статуса от настоящего бизнес-статуса `new`.

---

## 7. Генерация Go-кода

Из корня проекта выполните:

```bash
protoc \
  -I proto \
  --go_out=. \
  --go_opt=module=example.com/order-service \
  --go-grpc_out=. \
  --go-grpc_opt=module=example.com/order-service \
  proto/orders/v1/orders.proto
```

Если имя вашего модуля отличается, замените `example.com/order-service` в обоих параметрах `module`.

После выполнения должны появиться:

```text
gen/orders/v1/orders.pb.go
gen/orders/v1/orders_grpc.pb.go
```

Первый файл содержит protobuf-сообщения и enum. Второй — интерфейсы клиента и сервера.

### Удобная команда `go generate`

Чтобы не запоминать длинную команду, можно создать `proto/generate.go`:

```go
package proto

//go:generate protoc -I . --go_out=.. --go_opt=module=example.com/order-service --go-grpc_out=.. --go-grpc_opt=module=example.com/order-service orders/v1/orders.proto
```

После этого генерация запускается так:

```bash
go generate ./proto/...
```

Не добавляйте пробел между `//` и `go:generate`.

---

## 8. Интерфейс бизнес-сервиса для gRPC-адаптера

gRPC-слой зависит от небольшого интерфейса, а не от PostgreSQL-репозитория напрямую.

Файл `internal/grpcapi/server.go` начинается так:

```go
package grpcapi

import (
	"context"

	ordersv1 "example.com/order-service/gen/orders/v1"
	"example.com/order-service/internal/order"
)

type OrderService interface {
	GetByID(ctx context.Context, id int64) (order.Order, error)
	History(ctx context.Context, id int64) ([]order.StatusChange, error)
}

type Server struct {
	ordersv1.UnimplementedOrderServiceServer
	service OrderService
}

func NewServer(service OrderService) *Server {
	return &Server{service: service}
}
```

Структура встраивает `UnimplementedOrderServiceServer`. Это сохраняет совместимость реализации при добавлении новых RPC-методов в контракт.

---

## 9. Преобразование доменных моделей в protobuf

Не передавайте сгенерированные protobuf-типы внутрь бизнес-логики. Используйте отдельные функции преобразования.

Файл `internal/grpcapi/mapper.go`:

```go
package grpcapi

import (
	ordersv1 "example.com/order-service/gen/orders/v1"
	"example.com/order-service/internal/order"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func orderToProto(value order.Order) *ordersv1.Order {
	items := make([]*ordersv1.Item, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, &ordersv1.Item{
			Name:     item.Name,
			Quantity: int64(item.Quantity),
			Price:    item.Price,
		})
	}

	return &ordersv1.Order{
		Id:         value.ID,
		Items:      items,
		TotalPrice: value.TotalPrice,
		Status:     statusToProto(value.Status),
		CreatedAt:  timestamppb.New(value.CreatedAt),
	}
}

func historyToProto(history []order.StatusChange) []*ordersv1.StatusChange {
	result := make([]*ordersv1.StatusChange, 0, len(history))
	for _, change := range history {
		result = append(result, &ordersv1.StatusChange{
			Status:    statusToProto(change.Status),
			ChangedAt: timestamppb.New(change.ChangedAt),
		})
	}
	return result
}

func statusToProto(value order.Status) ordersv1.OrderStatus {
	switch value {
	case order.StatusNew:
		return ordersv1.OrderStatus_ORDER_STATUS_NEW
	case order.StatusProcessing:
		return ordersv1.OrderStatus_ORDER_STATUS_PROCESSING
	case order.StatusCompleted:
		return ordersv1.OrderStatus_ORDER_STATUS_COMPLETED
	case order.StatusCancelled:
		return ordersv1.OrderStatus_ORDER_STATUS_CANCELLED
	default:
		return ordersv1.OrderStatus_ORDER_STATUS_UNSPECIFIED
	}
}
```

Обратите внимание: REST DTO, protobuf DTO и доменная модель могут выглядеть похоже, но принадлежат разным слоям. Их явное преобразование защищает бизнес-логику от изменений транспортного контракта.

---

## 10. Преобразование ошибок в gRPC status codes

В gRPC нельзя возвращать клиенту произвольную внутреннюю ошибку PostgreSQL. Ошибка преобразуется в понятный status code.

Файл `internal/grpcapi/errors.go`:

```go
package grpcapi

import (
	"context"
	"errors"

	"example.com/order-service/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, order.ErrOrderNotFound):
		return status.Error(codes.NotFound, "order not found")
	case errors.Is(err, order.ErrInvalidOrder),
		errors.Is(err, order.ErrInvalidStatus):
		return status.Error(codes.InvalidArgument, "invalid request")
	case errors.Is(err, order.ErrInvalidStatusTransition):
		return status.Error(codes.FailedPrecondition, "status transition is not allowed")
	case errors.Is(err, order.ErrConcurrentUpdate):
		return status.Error(codes.Aborted, "order was concurrently updated")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
```

Рекомендуемое сопоставление:

| Предметная ситуация | gRPC code |
|---|---|
| Некорректный ID или входные данные | `InvalidArgument` |
| Заказ не найден | `NotFound` |
| Переход статуса запрещён текущим состоянием | `FailedPrecondition` |
| Конкурентное обновление | `Aborted` |
| Клиент отменил запрос | `Canceled` |
| Истёк deadline | `DeadlineExceeded` |
| Временная недоступность зависимости | `Unavailable` |
| Неизвестная внутренняя ошибка | `Internal` |

Для распознавания обёрнутых ошибок используется `errors.Is`.

Не возвращайте клиенту:

- SQL-запрос;
- строку подключения;
- внутреннюю ошибку драйвера;
- stack trace;
- секреты конфигурации.

Подробную ошибку можно записать в структурированный лог на сервере, а клиенту вернуть безопасное сообщение.

---

## 11. Реализация gRPC-методов

Продолжите файл `internal/grpcapi/server.go`:

```go
func (s *Server) GetOrder(
	ctx context.Context,
	req *ordersv1.GetOrderRequest,
) (*ordersv1.GetOrderResponse, error) {
	if req.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "id must be positive")
	}

	value, err := s.service.GetByID(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}

	return &ordersv1.GetOrderResponse{
		Order: orderToProto(value),
	}, nil
}

func (s *Server) GetOrderHistory(
	ctx context.Context,
	req *ordersv1.GetOrderHistoryRequest,
) (*ordersv1.GetOrderHistoryResponse, error) {
	if req.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "id must be positive")
	}

	history, err := s.service.History(ctx, req.GetId())
	if err != nil {
		return nil, mapError(err)
	}

	return &ordersv1.GetOrderHistoryResponse{
		History: historyToProto(history),
	}, nil
}
```

Добавьте недостающие импорты в `server.go`:

```go
import (
	"context"

	ordersv1 "example.com/order-service/gen/orders/v1"
	"example.com/order-service/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)
```

### Как проходит context

gRPC сам передаёт `ctx` в метод сервера:

```text
gRPC client deadline
    ↓
gRPC server method ctx
    ↓
OrderService.GetByID(ctx, id)
    ↓
Repository.GetByID(ctx, id)
    ↓
PostgreSQL query with ctx
```

Не заменяйте входящий контекст на `context.Background()`:

```go
// Плохо: отмена клиента и deadline потеряются.
value, err := s.service.GetByID(context.Background(), req.GetId())
```

Правильно:

```go
value, err := s.service.GetByID(ctx, req.GetId())
```

---

## 12. Запуск gRPC-сервера

В точке сборки приложения создайте TCP listener и gRPC server:

```go
grpcListener, err := net.Listen("tcp", cfg.GRPCAddress)
if err != nil {
	log.Fatal(err)
}

grpcServer := grpc.NewServer()

ordersv1.RegisterOrderServiceServer(
	grpcServer,
	grpcapi.NewServer(orderService),
)

go func() {
	logger.Info("gRPC server started", "address", cfg.GRPCAddress)

	if err := grpcServer.Serve(grpcListener); err != nil {
		logger.Error("gRPC server stopped", "error", err)
	}
}()
```

Необходимые импорты:

```go
import (
	"net"

	ordersv1 "example.com/order-service/gen/orders/v1"
	"example.com/order-service/internal/grpcapi"
	"google.golang.org/grpc"
)
```

Добавьте адрес в конфигурацию:

```dotenv
GRPC_ADDRESS=:9090
```

HTTP- и gRPC-серверы получают один экземпляр `orderService`:

```text
HTTP :8080 ─┐
            ├── orderService ── PostgreSQL
gRPC :9090 ─┘
```

Это не дублирование сервиса. Это два транспортных входа в одну бизнес-логику.

---

## 13. Graceful shutdown gRPC-сервера

При остановке приложения нужно завершать не только HTTP-сервер и Worker Pool, но и gRPC-сервер.

`GracefulStop` прекращает приём новых RPC и ожидает завершения активных. Чтобы приложение не зависло навсегда, после общего таймаута вызывается принудительный `Stop`.

```go
func stopGRPC(ctx context.Context, server *grpc.Server) {
	done := make(chan struct{})

	go func() {
		server.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
		// Активные RPC завершились.
	case <-ctx.Done():
		server.Stop()
		<-done
	}
}
```

Фрагмент общего shutdown:

```go
<-signalCtx.Done()

shutdownCtx, cancel := context.WithTimeout(
	context.Background(),
	cfg.ShutdownTimeout,
)
defer cancel()

var shutdownWG sync.WaitGroup
shutdownWG.Add(2)

go func() {
	defer shutdownWG.Done()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP shutdown failed", "error", err)
	}
}()

go func() {
	defer shutdownWG.Done()
	stopGRPC(shutdownCtx, grpcServer)
}()

shutdownWG.Wait()

// После остановки входящих запросов завершите Worker Pool
// и закройте пул соединений PostgreSQL в порядке,
// принятом в архитектуре вашего проекта.
```

Не запускайте второй независимый обработчик сигналов ОС только для gRPC. HTTP, gRPC, Worker Pool и БД должны участвовать в одном управляемом жизненном цикле приложения.

---

## 14. Минимальный gRPC-клиент

Клиент доказывает, что контракт работает не только внутри теста.

Создайте `cmd/grpc-client/main.go`:

```go
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	ordersv1 "example.com/order-service/gen/orders/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
)

func main() {
	address := flag.String("address", "localhost:9090", "gRPC server address")
	orderID := flag.Int64("id", 1, "order ID")
	history := flag.Bool("history", false, "request order history")
	flag.Parse()

	conn, err := grpc.NewClient(
		*address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	client := ordersv1.NewOrderServiceClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if *history {
		response, err := client.GetOrderHistory(ctx, &ordersv1.GetOrderHistoryRequest{
			Id: *orderID,
		})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(protojson.Format(response))
		return
	}

	response, err := client.GetOrder(ctx, &ordersv1.GetOrderRequest{
		Id: *orderID,
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(protojson.Format(response))
}
```

Для локального учебного запуска используется `insecure.NewCredentials()`, то есть соединение без TLS. Это допустимо только для локальной демонстрации. В production требуется защищённое соединение.

### Почему клиент задаёт deadline

По умолчанию RPC может ожидать ответ очень долго. Клиент должен задавать реалистичный deadline:

```go
ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
defer cancel()
```

Если время истечёт, клиент получит `DeadlineExceeded`, а серверный контекст будет отменён. Сервер должен прекратить связанную работу.

---

## 15. Проверка вручную

### 15.1. Подготовить данные через REST

Создайте заказ обычным HTTP-запросом:

```bash
curl -i \
  -X POST http://localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{
    "items": [
      {"name":"coffee","quantity":2,"price":350}
    ]
  }'
```

Запомните идентификатор созданного заказа.

Если выполнено задание по JWT, добавьте к REST-запросу Bearer-токен. JWT для gRPC в этом минимальном материале не требуется.

### 15.2. Получить заказ через gRPC

```bash
go run ./cmd/grpc-client -id 1
```

### 15.3. Получить историю

```bash
go run ./cmd/grpc-client -id 1 -history
```

### 15.4. Проверить ошибку

```bash
go run ./cmd/grpc-client -id 999999
```

В ошибке должен присутствовать gRPC-код `NotFound`, а не SQL-ошибка.

### 15.5. Проверить REST после добавления gRPC

```bash
curl -i http://localhost:8080/api/v1/orders/1
```

REST API должен продолжать работать.

---

## 16. Необязательная проверка через grpcurl

`grpcurl` позволяет вызывать gRPC-сервис из терминала. Для просмотра списка сервисов сервер должен зарегистрировать reflection:

```go
import "google.golang.org/grpc/reflection"

reflection.Register(grpcServer)
```

После этого можно выполнить:

```bash
grpcurl -plaintext localhost:9090 list
```

Получение заказа:

```bash
grpcurl \
  -plaintext \
  -d '{"id": 1}' \
  localhost:9090 \
  orders.v1.OrderService/GetOrder
```

Reflection и `grpcurl` удобны для разработки, но не являются обязательными для получения баллов, если в проекте есть работающий Go-клиент.

---

## 17. Интеграционный тест через bufconn

`bufconn` позволяет запустить настоящий gRPC-сервер в памяти без занятия TCP-порта.

Файл `internal/grpcapi/server_test.go`:

```go
package grpcapi

import (
	"context"
	"net"
	"testing"
	"time"

	ordersv1 "example.com/order-service/gen/orders/v1"
	"example.com/order-service/internal/order"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"github.com/stretchr/testify/require"
)

const bufferSize = 1024 * 1024

type stubOrderService struct {
	getByID func(context.Context, int64) (order.Order, error)
	history func(context.Context, int64) ([]order.StatusChange, error)
}

func (s stubOrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return s.getByID(ctx, id)
}

func (s stubOrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	return s.history(ctx, id)
}

func TestGetOrder(t *testing.T) {
	createdAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	service := stubOrderService{
		getByID: func(ctx context.Context, id int64) (order.Order, error) {
			require.Equal(t, int64(42), id)
			return order.Order{
				ID:         42,
				Items:      []order.Item{{Name: "coffee", Quantity: 2, Price: 350}},
				TotalPrice: 700,
				Status:     order.StatusNew,
				CreatedAt:  createdAt,
			}, nil
		},
		history: func(context.Context, int64) ([]order.StatusChange, error) {
			return nil, nil
		},
	}

	client, cleanup := newTestClient(t, service)
	defer cleanup()

	response, err := client.GetOrder(
		context.Background(),
		&ordersv1.GetOrderRequest{Id: 42},
	)
	require.NoError(t, err)
	require.Equal(t, int64(42), response.GetOrder().GetId())
	require.Equal(t, int64(700), response.GetOrder().GetTotalPrice())
	require.Equal(
		t,
		ordersv1.OrderStatus_ORDER_STATUS_NEW,
		response.GetOrder().GetStatus(),
	)
}

func TestGetOrderReturnsNotFound(t *testing.T) {
	service := stubOrderService{
		getByID: func(context.Context, int64) (order.Order, error) {
			return order.Order{}, order.ErrOrderNotFound
		},
		history: func(context.Context, int64) ([]order.StatusChange, error) {
			return nil, nil
		},
	}

	client, cleanup := newTestClient(t, service)
	defer cleanup()

	_, err := client.GetOrder(
		context.Background(),
		&ordersv1.GetOrderRequest{Id: 999},
	)
	require.Error(t, err)
	require.Equal(t, codes.NotFound, status.Code(err))
}

func newTestClient(
	t *testing.T,
	service OrderService,
) (ordersv1.OrderServiceClient, func()) {
	t.Helper()

	listener := bufconn.Listen(bufferSize)
	server := grpc.NewServer()
	ordersv1.RegisterOrderServiceServer(server, NewServer(service))

	go func() {
		_ = server.Serve(listener)
	}()

	dialer := func(context.Context, string) (net.Conn, error) {
		return listener.Dial()
	}

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)

	cleanup := func() {
		_ = conn.Close()
		server.Stop()
		_ = listener.Close()
	}

	return ordersv1.NewOrderServiceClient(conn), cleanup
}
```

Минимальный набор тестов:

- существующий заказ возвращается корректно;
- неизвестный заказ возвращает `NotFound`;
- неположительный ID возвращает `InvalidArgument`;
- история преобразуется без потери статусов и времени;
- отменённый контекст приводит к `Canceled`;
- истёкший deadline приводит к `DeadlineExceeded`;
- внутренняя ошибка не раскрывается и возвращается как `Internal`.

После реализации запустите:

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

---

## 18. Логирование через unary interceptor

Interceptor в gRPC похож на HTTP middleware. Он выполняется до и после RPC-метода.

Пример простого логирующего interceptor:

```go
func loggingInterceptor(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		startedAt := time.Now()

		response, err := handler(ctx, req)

		logger.InfoContext(ctx, "gRPC request completed",
			"method", info.FullMethod,
			"code", status.Code(err).String(),
			"duration", time.Since(startedAt),
		)

		return response, err
	}
}
```

Подключение:

```go
grpcServer := grpc.NewServer(
	grpc.UnaryInterceptor(loggingInterceptor(logger)),
)
```

Не логируйте целиком все запросы и ответы: они могут содержать чувствительные данные и быть большими. Для учебного проекта достаточно метода, кода результата, продолжительности и request ID, если он реализован.

---

## 19. Альтернативное усложнение: отдельный фоновый сервис

После минимального варианта можно вынести обработку события заказа в отдельное приложение:

```text
Order API
  │
  │ gRPC ProcessOrder(order_id)
  ▼
Notification/Receipt service
```

Для такого варианта потребуется:

- отдельный `.proto`-контракт;
- второй `main`;
- gRPC-сервер фонового сервиса;
- gRPC-клиент в основном приложении;
- deadline на каждый вызов;
- обработка `Unavailable`;
- корректное закрытие `ClientConn`;
- интеграционный тест взаимодействия.

Это усложнение не нужно выполнять одновременно с минимальным `GetOrder`, если согласованный с преподавателем gRPC-сценарий уже полностью демонстрирует контракт, сервер, клиент, context и status codes.

Не делайте отдельный сервис только ради дополнительной директории. Граница сервиса должна иметь понятную ответственность.

---

## 20. Что добавить в README

README должен содержать:

1. Зачем в проект добавлен gRPC.
2. Какие RPC-методы реализованы.
3. Где находится `.proto`-контракт.
4. Как установить инструменты генерации.
5. Как повторно сгенерировать Go-код.
6. Какой порт использует gRPC-сервер.
7. Как запустить HTTP и gRPC.
8. Как запустить клиент.
9. Как проверить положительный и отрицательный сценарии.
10. Как предметные ошибки сопоставлены с gRPC status codes.
11. Как gRPC участвует в graceful shutdown.
12. Какие ограничения есть у учебной реализации, например отсутствие TLS.

---

## 21. Типичные ошибки

### REST заменён на gRPC

По заданию REST API обязателен. gRPC добавляется как второй транспорт.

### Бизнес-логика продублирована в gRPC-сервере

gRPC-метод должен вызвать существующий `OrderService`, а не повторять SQL и правила статусов.

### Сгенерированные файлы редактируются вручную

Изменения исчезнут при следующем запуске `protoc`. Меняйте `.proto` или mapper.

### Не указан `go_package`

Генератору Go нужен корректный путь импорта для выходного пакета.

### Изменён номер существующего protobuf-поля

Это может нарушить совместимость с уже выпущенными клиентами. Добавляйте новые номера, а удалённые резервируйте.

### Сервер возвращает обычную Go-ошибку

Клиент получает неинформативный `Unknown` или внутреннее сообщение. Предметные ошибки нужно преобразовывать через `status.Error`.

### Клиент не устанавливает deadline

RPC может ждать ответ неопределённо долго. Клиент задаёт `context.WithTimeout`.

### Сервер теряет входящий context

Если использовать `context.Background()`, отмена и deadline клиента не дойдут до PostgreSQL.

### Используется `grpcServer.Stop()` без graceful-попытки

Активные RPC обрываются сразу. Сначала используется `GracefulStop`, а `Stop` — только после таймаута.

### Локальный insecure-режим считается production-решением

`insecure.NewCredentials()` подходит для локальной учебной среды. Межсервисное взаимодействие в production требует TLS или другого согласованного механизма защиты.

---

## 22. Критерии готовности

Задание можно считать выполненным, если:

- [ ] обязательный HTTP REST API продолжает работать;
- [ ] существует версионированный `.proto`-контракт;
- [ ] указан корректный `go_package`;
- [ ] Go-код сгенерирован командами `protoc-gen-go` и `protoc-gen-go-grpc`;
- [ ] сгенерированные файлы не редактировались вручную;
- [ ] gRPC-сервер зарегистрирован и запускается на отдельном порту;
- [ ] реализованы минимум один содержательный RPC и клиент к нему;
- [ ] gRPC-слой вызывает существующий бизнес-сервис;
- [ ] protobuf DTO преобразуются в доменные модели или обратно в отдельном mapper;
- [ ] входящий context передаётся в service и repository;
- [ ] клиент устанавливает deadline;
- [ ] предметные ошибки преобразуются в корректные gRPC status codes;
- [ ] внутренние ошибки и данные БД не раскрываются клиенту;
- [ ] gRPC-сервер участвует в graceful shutdown;
- [ ] положительный и отрицательный сценарии покрыты тестами;
- [ ] запуск, генерация и проверка описаны в README;
- [ ] студент может объяснить путь запроса от клиента до PostgreSQL.

---

## 23. Вопросы для самопроверки

1. Чем gRPC отличается от REST API?
2. Для чего нужен `.proto`-контракт?
3. Что генерируют `protoc-gen-go` и `protoc-gen-go-grpc`?
4. Чем `package` отличается от `go_package`?
5. Почему нельзя переиспользовать номер удалённого protobuf-поля?
6. Почему первый элемент enum имеет значение `0`?
7. Почему protobuf-типы не следует использовать как основную доменную модель?
8. Где должна находиться бизнес-логика: в gRPC-сервере или в service layer?
9. Как deadline клиента попадает в PostgreSQL-запрос?
10. Какой status code следует вернуть, если заказ не найден?
11. Чем `InvalidArgument` отличается от `FailedPrecondition`?
12. Зачем нужны `GracefulStop` и резервный `Stop`?
13. Почему локальный `insecure.NewCredentials()` нельзя считать production-защитой?
14. Почему добавление gRPC не должно ломать REST API?

---

## 24. Полезные материалы

- [Введение в gRPC](https://grpc.io/docs/what-is-grpc/introduction/)
- [Quick start gRPC для Go](https://grpc.io/docs/languages/go/quickstart/)
- [Сгенерированный gRPC-код для Go](https://grpc.io/docs/languages/go/generated-code/)
- [gRPC status codes](https://grpc.io/docs/guides/status-codes/)
- [Deadlines в gRPC](https://grpc.io/docs/guides/deadlines/)
- [Генерация Go-кода из Protocol Buffers](https://protobuf.dev/reference/go/go-generated/)
- [Основы Protocol Buffers для Go](https://protobuf.dev/getting-started/gotutorial/)
