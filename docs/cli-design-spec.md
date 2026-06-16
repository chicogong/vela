# Vela CLI 设计规格

> 团队交接文档。基于现有代码结构，定义 CLI 引入的完整技术方案。

## 1. 架构总览

### 1.1 Hybrid 模式

CLI 支持两种运行模式，通过 `--server` 全局 flag 切换：

| 模式 | 触发条件 | 实现 | 适用场景 |
|------|---------|------|---------|
| Local | `--server` 未设置（默认） | `LocalClient`，进程内直接调用 engine/adapter/graph | 开发测试、5分钟体验、单机部署 |
| Remote | `--server http://host:port` | `HTTPClient`，调用 Vela REST API | 生产环境、远程服务、CI/CD |

### 1.2 核心抽象：Client 接口

```
CLI commands ──→ Client interface ←── MCP Server HandleToolCall
                   ├── LocalClient   (in-process)
                   └── HTTPClient    (remote)
```

**关键约束**：MCP Server 的 `HandleToolCall` 和 CLI 子命令必须走同一个 `Client` 接口。不允许 CLI 走 Client、MCP 走直接调用的分叉。

### 1.3 依赖关系

```
Phase 0: cobra 重构（零新依赖）
Phase 1: Client 接口 + LocalClient（零新依赖，engine/adapter/graph 已就位）
Phase 2: REST API + HTTPClient（需要先实现 REST handler）
```

---

## 2. 目录结构

```
implementations/go/
├── cmd/
│   └── vela/
│       ├── main.go          # root command + cobra 初始化
│       ├── serve.go         # vela serve
│       ├── store.go         # vela store
│       ├── find.go          # vela find
│       ├── compile.go       # vela compile
│       ├── entity.go        # vela entity (get/query/neighbors)
│       └── version.go       # vela version
├── internal/
│   ├── adapter/             # 不变
│   ├── client/              # 新增：Client 接口 + LocalClient + HTTPClient
│   │   ├── client.go        # Client interface 定义
│   │   ├── local.go         # LocalClient 实现
│   │   ├── http.go          # HTTPClient 实现（Phase 2）
│   │   └── output.go        # 输出格式化（table/json）
│   ├── compile/             # 不变
│   ├── config/              # 扩展：加 viper 加载
│   ├── entity/              # 不变
│   ├── ingest/              # 不变
│   └── search/              # 不变
├── mcp/
│   └── server.go            # 重构：HandleToolCall 走 Client 接口
└── go.mod                   # 新增：cobra + viper 依赖
```

---

## 3. Client 接口定义

```go
package client

import "context"

// Client is the unified interface for Vela operations.
// Both CLI commands and MCP server use this interface.
// Implementation determines local vs remote mode.
type Client interface {
    // Store ingests documents into a collection.
    Store(ctx context.Context, params *StoreParams) (*StoreResult, error)

    // Find searches compiled knowledge.
    Find(ctx context.Context, params *FindParams) (*FindResult, error)

    // Compile triggers knowledge compilation on a collection.
    Compile(ctx context.Context, params *CompileParams) (*CompileResult, error)

    // GetEntity retrieves an entity by ID with optional relation expansion.
    GetEntity(ctx context.Context, params *GetEntityParams) (*GetEntityResult, error)

    // QueryEntities queries entities with filters.
    QueryEntities(ctx context.Context, params *QueryEntitiesParams) (*QueryEntitiesResult, error)
}

// ---- Store ----

type StoreParams struct {
    Collection string
    Documents  []Document
    AutoEmbed  bool
    Upsert     bool
}

type Document struct {
    ID       string
    Content  string
    Source   string
    Metadata map[string]string
}

type StoreResult struct {
    Ingested int
    IDs      []string
}

// ---- Find ----

type FindParams struct {
    Query           string
    Collection      string
    Mode            string // "hybrid", "bm25", "knn"
    TopK            int
    ExpandEntities  bool
    RelationDepth   int
}

type FindResult struct {
    Results []ScoredDoc
    Total   int64
    RelatedEntities []string // populated when ExpandEntities=true
}

type ScoredDoc struct {
    ID       string
    Content  string
    Score    float64
    Metadata map[string]string
    Source   string
}

// ---- Compile ----

type CompileParams struct {
    Collection       string
    EnableEnrich     bool
    ConflictStrategy string // "merge", "keep_both", "flag"
    FullRecompile    bool
}

type CompileResult struct {
    JobID     string
    Processed int
    Entities  int
    Relations int
    Enriched  bool
}

// ---- GetEntity ----

type GetEntityParams struct {
    ID              string
    IncludeRelations bool
    RelationDepth   int
    RelationTypes   []string
}

type GetEntityResult struct {
    Entity          EntityInfo
    Outgoing        []RelationInfo
    Incoming        []RelationInfo
    RelatedEntities []EntityInfo
}

type EntityInfo struct {
    ID          string
    Name        string
    Type        string
    Confidence  float64
    SourceCount int
    Collection  string
}

type RelationInfo struct {
    SourceID     string
    TargetID     string
    RelationType string
    Confidence   float64
}

// ---- QueryEntities ----

type QueryEntitiesParams struct {
    Collection     string
    EntityType     string
    MinConfidence  float64
    MinSourceCount int
    Limit          int
}

type QueryEntitiesResult struct {
    Entities []EntityInfo
    Total    int64
}
```

### 3.1 LocalClient 实现

```go
package client

// LocalClient calls engine/adapter/graph in-process.
// No network, no server required.
type LocalClient struct {
    engine  *search.Engine
    adapter adapter.Adapter
    graph   *entity.Graph
    compile *compile.Compiler
}

func NewLocalClient(cfg *config.Config) *LocalClient {
    // 1. Create adapter (same logic as current main.go)
    var a adapter.Adapter
    switch cfg.Storage.Type {
    case "memory":
        a = memory.New()
    // case "elasticsearch": ...
    }

    // 2. Create engine, graph, compiler
    engine := search.NewHybridEngine(&search.NoopReranker{})
    graph := entity.NewGraph()

    return &LocalClient{
        engine:  engine,
        adapter: a,
        graph:   graph,
    }
}

func (c *LocalClient) Store(ctx context.Context, p *StoreParams) (*StoreResult, error) {
    var docs []adapter.Document
    for _, d := range p.Documents {
        docs = append(docs, adapter.Document{
            ID:       d.ID,
            Content:  d.Content,
            Source:   d.Source,
            Metadata: d.Metadata,
        })
    }

    resp, err := c.adapter.Ingest(ctx, &adapter.IngestRequest{
        Collection: p.Collection,
        Documents:  docs,
        AutoEmbed:  p.AutoEmbed,
        Upsert:     p.Upsert,
    })
    if err != nil {
        return nil, err
    }

    return &StoreResult{
        Ingested: resp.Ingested,
        IDs:      resp.IDs,
    }, nil
}

// Find, Compile, GetEntity, QueryEntities 类似，
// 将 client 层参数转换为 internal 层调用。
```

### 3.2 HTTPClient 实现（Phase 2）

```go
package client

import (
    "bytes"
    "encoding/json"
    "net/http"
)

type HTTPClient struct {
    baseURL    string
    httpClient *http.Client
}

func NewHTTPClient(serverURL string) *HTTPClient {
    return &HTTPClient{
        baseURL:    serverURL,
        httpClient: &http.Client{},
    }
}

func (c *HTTPClient) Store(ctx context.Context, p *StoreParams) (*StoreResult, error) {
    body, _ := json.Marshal(p)
    req, _ := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/v1/ingest", bytes.NewReader(body))
    req.Header.Set("Content-Type", "application/json")

    resp, err := c.httpClient.Do(req)
    // ... parse response
}
```

---

## 4. REST API 设计

### 4.1 端点设计

基于 architecture.md 已有的端点，补充完整规范：

| 方法 | 路径 | 说明 | Phase |
|------|------|------|-------|
| `POST` | `/v1/ingest` | 写入文档 | 2 |
| `POST` | `/v1/search` | 检索编译产物 | 2 |
| `POST` | `/v1/compile` | 触发编译 | 2 |
| `GET` | `/v1/compile/{job_id}` | 查询编译状态 | 2 |
| `GET` | `/v1/entities/{id}` | 获取实体 + N-hop | 2 |
| `POST` | `/v1/entities/query` | 按条件查询实体 | 2 |
| `DELETE` | `/v1/documents` | 删除文档 | 2 |
| `GET` | `/v1/health` | 健康检查 | 2 |

### 4.2 请求/响应格式

**POST /v1/ingest**

```json
// Request
{
  "collection": "wiki",
  "documents": [
    {
      "id": "doc-1",
      "content": "Machine learning is a subset of AI...",
      "source": "wiki",
      "metadata": {"category": "tech"}
    }
  ],
  "auto_embed": true,
  "upsert": true
}

// Response 200
{
  "ingested": 1,
  "ids": ["doc-1"]
}
```

**POST /v1/search**

```json
// Request
{
  "query": "machine learning",
  "collection": "wiki",
  "mode": "hybrid",
  "top_k": 10,
  "filters": [
    {"field": "category", "op": "eq", "value": "tech"}
  ]
}

// Response 200
{
  "results": [
    {
      "id": "doc-1",
      "content": "Machine learning is a subset of AI...",
      "score": 0.95,
      "source": "wiki",
      "metadata": {"category": "tech"}
    }
  ],
  "total": 1
}
```

**POST /v1/compile**

```json
// Request
{
  "collection": "wiki",
  "enable_enrich": true,
  "conflict_strategy": "merge",
  "full_recompile": false
}

// Response 202 Accepted（编译为异步任务）
{
  "job_id": "compile-wiki-1700000000",
  "status": "running"
}
```

**GET /v1/compile/{job_id}**

```json
// Response 200
{
  "job_id": "compile-wiki-1700000000",
  "status": "completed",
  "processed": 42,
  "entities": 15,
  "relations": 28,
  "enriched": true
}
```

**GET /v1/entities/{id}?relation_depth=2**

```json
// Response 200
{
  "entity": {
    "id": "entity-ml",
    "name": "Machine Learning",
    "type": "CONCEPT",
    "confidence": 0.92,
    "source_count": 3,
    "collection": "wiki"
  },
  "outgoing": [
    {
      "source_id": "entity-ml",
      "target_id": "entity-ai",
      "relation_type": "is_subset_of",
      "confidence": 0.95
    }
  ],
  "related_entities": [...]
}
```

### 4.3 错误响应格式

所有错误统一格式：

```json
{
  "error": {
    "code": "COLLECTION_NOT_FOUND",
    "message": "Collection 'xyz' does not exist",
    "details": {}
  }
}
```

**错误码表**：

| HTTP Status | Code | 说明 |
|-------------|------|------|
| 400 | `INVALID_REQUEST` | 请求参数错误 |
| 404 | `COLLECTION_NOT_FOUND` | 集合不存在 |
| 404 | `ENTITY_NOT_FOUND` | 实体不存在 |
| 409 | `COMPILE_IN_PROGRESS` | 编译正在进行 |
| 422 | `VALIDATION_ERROR` | 参数校验失败 |
| 500 | `INTERNAL_ERROR` | 内部错误 |
| 503 | `STORAGE_ERROR` | 存储后端不可用 |

---

## 5. Config 文件格式

### 5.1 文件位置（优先级从高到低）

1. `--config /path/to/vela.yaml`（CLI 显式指定）
2. `./vela.yaml`（当前工作目录）
3. `~/.vela.yaml`（用户主目录）

### 5.2 合并策略

```
DefaultConfig() → vela.yaml → 环境变量 → CLI flags
（后者覆盖前者）
```

使用 viper 实现：
```go
viper.SetConfigName("vela")
viper.SetConfigType("yaml")
viper.AddConfigPath(".")
viper.AddConfigPath("$HOME")
viper.AutomaticEnv()
viper.SetEnvPrefix("VELA")
```

### 5.3 完整配置示例

```yaml
# vela.yaml

# Server mode 配置（vela serve 使用）
server:
  grpc_port: 50051
  http_port: 8080

# 存储后端
storage:
  type: memory                    # memory | elasticsearch
  elasticsearch:
    addresses:
      - "http://localhost:9200"
    index_prefix: "vela_"

# 检索配置
search:
  default_mode: hybrid            # hybrid | bm25 | knn
  rrf_constant: 60
  default_top_k: 10
  candidates_per_strategy: 100

# 编译配置
compile:
  enable_enrich: true
  llm_model: "gpt-4"
  entity_confidence_threshold: 0.7
  concept_source_threshold: 2
  conflict_strategy: merge        # merge | keep_both | flag
  max_relation_depth: 3

# MCP 配置
mcp:
  enabled: true
  transport: stdio                # stdio | http | sse

# 实体图配置
entity_graph:
  persist: false
  sqlite_path: "vela_entities.db"
  max_hops: 3

# CLI 专用配置
cli:
  server: ""                      # 空 = local 模式，URL = remote 模式
  output: table                   # table | json
```

### 5.4 环境变量映射

| 环境变量 | 对应配置 |
|---------|---------|
| `VELA_SERVER_GRPC_PORT` | `server.grpc_port` |
| `VELA_STORAGE_TYPE` | `storage.type` |
| `VELA_CLI_SERVER` | `cli.server` |
| `VELA_CLI_OUTPUT` | `cli.output` |

---

## 6. 命令详细设计

### 6.1 vela serve

```bash
vela serve [--config FILE] [--grpc-port PORT] [--http-port PORT]
```

当前 `main.go` 的行为，零改动迁移到 cobra command。server 模式下不使用 Client 接口，直接初始化 adapter/engine/graph 并监听端口。

### 6.2 vela store

```bash
vela store --collection NAME [--file PATH] [--source LABEL] [--no-auto-embed] [--no-upsert]
```

| Flag | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `--collection` | string | 必填 | 目标集合 |
| `--file` | path | stdin | 数据来源，支持 JSON Lines 格式 |
| `--source` | string | "" | 来源标识 |
| `--no-auto-embed` | bool | false | 禁用服务端自动计算向量 |
| `--no-upsert` | bool | false | 存在则跳过（默认 upsert） |

**输入格式**（JSON Lines，每行一个文档）：

```jsonl
{"id":"1","content":"Machine learning is...","source":"wiki"}
{"id":"2","content":"Deep learning is...","source":"paper"}
```

也支持 stdin pipe：`cat data.jsonl | vela store --collection docs`

### 6.3 vela find

```bash
vela find QUERY --collection NAME [--mode MODE] [--top-k N] [--expand-entities] [--depth N]
```

| Flag | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `QUERY` | arg | 必填 | 查询文本 |
| `--collection` | string | 必填 | 目标集合 |
| `--mode` | string | hybrid | hybrid / bm25 / knn |
| `--top-k` | int | 10 | 最大结果数 |
| `--expand-entities` | bool | false | 展开关联实体 |
| `--depth` | int | 2 | 实体遍历深度（max 5） |

### 6.4 vela compile

```bash
vela compile --collection NAME [--no-enrich] [--conflict STRATEGY] [--full-recompile]
```

| Flag | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `--collection` | string | 必填 | 目标集合 |
| `--no-enrich` | bool | false | 跳过 Enrich Pass（零 LLM 成本） |
| `--conflict` | string | merge | merge / keep_both / flag |
| `--full-recompile` | bool | false | 全量重编译 |

### 6.5 vela entity

```bash
# 获取单个实体
vela entity get ID [--depth N] [--relation-types TYPE1,TYPE2]

# 按条件查询实体
vela entity query --collection NAME [--type TYPE] [--min-confidence FLOAT] [--min-sources N]

# N-hop 邻居
vela entity neighbors ID [--depth N]
```

### 6.6 vela version

```bash
vela version
```

输出格式：
```
vela v0.1.0
  go: 1.22
  commit: abc1234
  built: 2026-06-16
```

版本信息通过 `ldflags` 注入：

```makefile
VERSION ?� $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)
DATE    ?= $(shell date -u +%Y-%m-%d)

build:
	cd implementations/go && go build -ldflags "\
		-X main.version=$(VERSION) \
		-X main.commit=$(COMMIT) \
		-X main.date=$(DATE)" \
		-o ../../bin/vela ./cmd/vela
```

---

## 7. 输出格式规范

### 7.1 Table 格式（默认，TTY 时）

**vela find** 输出：
```
ID        SCORE  SOURCE  CONTENT (truncated)
doc-1     0.95   wiki    Machine learning is a subset of AI...
doc-2     0.87   paper   Deep learning uses neural networks...
doc-3     0.72   wiki    Neural networks are inspired by...

3 results (hybrid mode, collection: wiki)
```

**vela compile** 输出：
```
Compile job: compile-wiki-1700000000
Status:      completed
Processed:   42 documents
Entities:    15 extracted
Relations:   28 mapped
Enriched:    yes (merge strategy)
```

**vela store** 输出：
```
Ingested 3 documents into collection "wiki"
IDs: doc-1, doc-2, doc-3
```

### 7.2 JSON 格式（--output json 或 pipe 时）

非 TTY 自动切换 json 格式，方便管道处理：

```json
{
  "results": [...],
  "total": 3,
  "mode": "hybrid",
  "collection": "wiki"
}
```

### 7.3 实现方式

```go
package client

import (
    "encoding/json"
    "fmt"
    "io"
    "os"
    "text/tabwriter"
)

type OutputFormat string

const (
    OutputTable OutputFormat = "table"
    OutputJSON  OutputFormat = "json"
)

// OutputWriter handles formatted output.
type OutputWriter struct {
    format OutputFormat
    out    io.Writer
}

func NewOutputWriter(format OutputFormat) *OutputWriter {
    // Auto-detect: if stdout is not a TTY, default to JSON
    if format == OutputTable && !isTTY() {
        format = OutputJSON
    }
    return &OutputWriter{format: format, out: os.Stdout}
}

func isTTY() bool {
    fi, _ := os.Stdout.Stat()
    return fi.Mode()&os.ModeCharDevice != 0
}

func (w *OutputWriter) WriteFind(result *FindResult) error {
    if w.format == OutputJSON {
        return json.NewEncoder(w.out).Encode(result)
    }
    return w.writeFindTable(result)
}

func (w *OutputWriter) writeFindTable(r *FindResult) error {
    tw := tabwriter.NewWriter(w.out, 0, 0, 2, ' ', 0)
    fmt.Fprintln(tw, "ID\tSCORE\tSOURCE\tCONTENT")
    for _, doc := range r.Results {
        content := truncate(doc.Content, 50)
        fmt.Fprintf(tw, "%s\t%.2f\t%s\t%s\n", doc.ID, doc.Score, doc.Source, content)
    }
    tw.Flush()
    fmt.Fprintf(w.out, "\n%d results\n", r.Total)
    return nil
}
```

---

## 8. MCP Server 重构

### 8.1 当前问题

`mcp/server.go` 的 `HandleToolCall` 直接调用 `engine.Search()`、`adapter.Ingest()`、`compile.Compiler.Run()`，逻辑和 CLI 重复。

### 8.2 重构方案

```go
// 重构前
type Server struct {
    engine  *search.Engine
    adapter adapter.Adapter
    graph   *entity.Graph
}

func (s *Server) HandleToolCall(ctx, toolName, args) (string, error) {
    switch toolName {
    case "vela-store":
        // 直接调 adapter.Ingest() — 50 行参数解析+调用
    case "vela-find":
        // 直接调 engine.Search() — 40 行
    case "vela-compile":
        // 直接调 compiler.Run() — 30 行
    }
}

// 重构后
type Server struct {
    client client.Client  // 唯一依赖
}

func NewServer(c client.Client) *Server {
    return &Server{client: c}
}

func (s *Server) HandleToolCall(ctx, toolName, args) (string, error) {
    switch toolName {
    case "vela-store":
        return s.handleStore(ctx, args)  // 解析 args → client.Store()
    case "vela-find":
        return s.handleFind(ctx, args)   // 解析 args → client.Find()
    case "vela-compile":
        return s.handleCompile(ctx, args) // 解析 args → client.Compile()
    }
}

func (s *Server) handleStore(ctx context.Context, args map[string]interface{}) (string, error) {
    // 只做参数解析 + 类型转换，业务逻辑全在 Client
    params := parseStoreParams(args)
    result, err := s.client.Store(ctx, params)
    if err != nil {
        return "", err
    }
    b, _ := json.Marshal(result)
    return string(b), nil
}
```

**好处**：
- CLI 和 MCP 的业务逻辑完全一致（同一个 Client 实现）
- 新增操作只需实现 Client 方法，CLI 和 MCP 自动获得
- 测试只需 mock Client 接口

---

## 9. Makefile 更新

```makefile
.PHONY: proto build test run clean docker cli cross-build

VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)
DATE    ?= $(shell date -u +%Y-%m-%d)

LDFLAGS = -X main.version=$(VERSION) \
          -X main.commit=$(COMMIT) \
          -X main.date=$(DATE)

# ---- Protobuf ----
proto:
	buf generate protocol/

# ---- Go ----
build:
	cd implementations/go && go build -ldflags "$(LDFLAGS)" -o ../../bin/vela ./cmd/vela

test:
	cd implementations/go && go test ./...

run:
	cd implementations/go && go run ./cmd/vela

tidy:
	cd implementations/go && go mod tidy

# ---- Cross-build ----
cross-build:
	@mkdir -p bin/
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/vela-linux-amd64 ./cmd/vela
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o bin/vela-darwin-arm64 ./cmd/vela
	GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/vela-darwin-amd64 ./cmd/vela
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o bin/vela-windows-amd64.exe ./cmd/vela

# ---- Docker ----
docker:
	docker compose -f docker/docker-compose.yml up -d

docker-down:
	docker compose -f docker/docker-compose.yml down

# ---- Clean ----
clean:
	rm -rf bin/
	docker compose -f docker/docker-compose.yml down -v
```

注意：`go build` 命令的 working directory 需要调整，确保在 `implementations/go/` 下执行。

---

## 10. 实施检查清单

### Phase 0：cobra 重构 ✅

- [x] 添加 cobra + viper 依赖
- [x] 创建 `cmd/vela/main.go` root command
- [x] 创建 `cmd/vela/serve.go`（迁移现有 main.go 逻辑）
- [x] 创建 `cmd/vela/version.go`
- [x] 验证 `vela serve` 行为与原 main.go 一致
- [x] 更新 Makefile（ldflags 版本注入）
- [x] 运行已有测试确保无回归

### Phase 1：LocalClient + 核心命令 ✅

- [x] 创建 `internal/client/client.go`（接口定义）
- [x] 创建 `internal/client/local.go`（LocalClient 实现）
- [x] 创建 `internal/client/output.go`（输出格式化）
- [x] 重构 `mcp/server.go`，HandleToolCall 走 Client
- [x] 创建 `cmd/vela/store.go`
- [x] 创建 `cmd/vela/find.go`
- [x] 创建 `cmd/vela/compile.go`
- [x] 扩展 `config/config.go`，加 viper 加载 + CLI 配置项
- [x] 测试：`vela store` + `vela find` 在 local 模式下可用
- [x] 测试：MCP `vela-find` 通过 Client 接口工作

### Phase 2：HTTPClient + Remote 模式 ✅

- [x] 实现 REST API handler（基于 Section 4 的端点设计）
- [x] 创建 `internal/client/http.go`（HTTPClient 实现）
- [x] 添加 `--server` 全局 flag
- [x] 创建 `cmd/vela/entity.go`（get/query/neighbors 子命令）
- [x] 测试：`vela find --server http://localhost:8080 "query"` 可用
- [x] 测试：`vela entity get <id>` 可用
- [x] REST API 集成测试（17 个端到端测试全通过）
- [x] HTTPClient → REST API round-trip 测试
- [x] OutputWriter 单元测试（JSON + table 双格式，10 个测试）

### Phase 3：检索质量 — 真实检索能力 ✅

- [x] ES Adapter：真 BM25 + kNN 向量检索 + hybrid RRF（Retriever API）
- [x] Embedding 服务：OpenAI-compatible client，Ingest 自动向量化，Find 自动 query embedding
- [x] Reranker：bge-reranker-v2-m3（TEI）/ Cross-Encoder / Jina 三种实现
- [x] LLM Enrich：OpenAI-compatible Chat client + CompileLLMClient 适配层
- [x] 评测框架：NDCG@K / Recall@K / Precision@K / MRR 计算 + 内置 3 个评测数据集
- [x] `vela eval` 命令：`--dataset` 选择数据集 + `--compare` 编译前后对比
- [x] Config 扩展：EmbeddingConfig + LLMConfig + RerankerAPIKey
- [x] LocalClient 重构：接入 Embedding + Reranker + LLM，编译产物写入 Entity Graph
