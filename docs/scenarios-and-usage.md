# Vela 场景定义与使用指南

---

## 一、Vela 解决什么问题

### 核心问题

> **知识无法积累——每次查询从零检索，没有编译，没有记忆**

传统 RAG 的问题：
1. 同一问题问 100 次，就推理 100 次——Token 成本高
2. 多数据源的信息冲突——查询时拼接，矛盾无法处理
3. Agent 无法做关系推理——传统引擎只返回文档片段
4. 检索能力无法被 Agent 发现——需要人类读文档写集成代码

**Vela 把 RAG 从"每次从零检索"变成"编译后高速查询"**。

### 用户画像

| 用户 | 痛点 | Vela 带来的价值 |
|------|------|---------------|
| **AI 应用开发者** | 搭 RAG 要拼 5-7 个组件 | 5 分钟体验编译，MCP 一行接入 |
| **RAG 工程师** | 知识无法积累，重复推理成本高 | 编译一次持续使用，增量更新 |
| **Agent 开发者** | 传统引擎无法做关系推理 | 引擎级实体图，N-hop < 10ms |
| **知识管理团队** | 多源知识冲突无法处理 | 编译时整合，三类冲突策略 |

---

## 二、核心场景

### 场景 1：企业知识库编译（最核心）

**问题**：企业有内部文档（Wiki/Confluence/飞书），需要 AI 助手基于文档回答问题。传统 RAG 每次查询都从零检索，没有知识积累。

**Vela 方案**：

```go
// 1. 写入文档
client.Ingest(ctx, &anrp.IngestRequest{
    Collection: "company-wiki",
    Documents:  wikiDocs,
    Source:     "wiki",
    AutoEmbed:  true,
})

// 2. 编译知识（核心差异化！）
compileResp, _ := client.TriggerCompile(ctx, &anrp.TriggerCompileRequest{
    Collection: "company-wiki",
    Options: &anrp.CompileOptions{
        ExtractEntities: true,
        ConflictStrategy: anrp.CONFLICT_STRATEGY_MERGE,
        ConceptSourceThreshold: 2,
    },
})

// 3. 查询编译产物（低成本、高质量）
resp, _ := client.Search(ctx, &anrp.SearchRequest{
    Query: "公司报销流程是什么",
    Mode:  anrp.SEARCH_MODE_HYBRID,
    TopK:  10,
})
// 编译后的查询：更快、更准、更省 token
```

**MCP 方式**（AI Agent 直接调用）：

```json
// Agent 自动发现 vela-compile 工具
{
  "tool": "vela-compile",
  "arguments": {
    "collection": "company-wiki",
    "extract_entities": true,
    "conflict_strategy": "MERGE"
  }
}
```

**效果**：
- 传统 RAG：每次查询都重新检索+推理，Token 成本 ~$0.05/query
- Vela 编译后：直接查编译产物，Token 成本 ~$0.001/query（50x 降低）

---

### 场景 2：多数据源知识整合

**问题**：知识来自多个系统（Wiki + 飞书 + Confluence），同一概念在不同系统中有冲突描述。

**Vela 方案**：

```go
// 1. 多源写入
client.Ingest(ctx, &anrp.IngestRequest{
    Collection: "knowledge-base",
    Documents:  wikiDocs,
    Source:     "wiki",
})
client.Ingest(ctx, &anrp.IngestRequest{
    Collection: "knowledge-base",
    Documents:  feishuDocs,
    Source:     "feishu",
})

// 2. 编译时自动整合冲突
client.TriggerCompile(ctx, &anrp.TriggerCompileRequest{
    Collection: "knowledge-base",
    Options: &anrp.CompileOptions{
        ConflictStrategy: anrp.CONFLICT_STRATEGY_MERGE,
        ConceptSourceThreshold: 2,  // ≥2 个来源才创建概念页
    },
})

// 3. 查询编译产物——冲突已解决
resp, _ := client.Search(ctx, &anrp.SearchRequest{
    Query: "iPhone 15 什么时候发布",
    Mode:  anrp.SEARCH_MODE_HYBRID,
    TopK:  5,
})
```

**冲突处理**：

| 冲突类型 | Vela 处理 | 示例 |
|---------|----------|------|
| 完全一致 | 自动合并 | "巴黎是法国首都" × 3 源 → 合并一条 |
| 不同但不矛盾 | 双保留 | "9月全球发布" + "10月中国发布" → 两条都保留 |
| 直接矛盾 | 标记待仲裁 | "支持5G" vs "不支持5G" → 标记 flag |

---

### 场景 3：Agent 关系推理

**问题**：AI Agent 需要回答"X 和 Y 什么关系"这类关系型问题，传统引擎只能返回文档片段。

**Vela 方案**：

```go
// 1. 知识编译自动提取实体和关系
client.TriggerCompile(ctx, &anrp.TriggerCompileRequest{
    Collection: "tech-papers",
    Options: &anrp.CompileOptions{
        ExtractEntities: true,
    },
})

// 2. 引擎级 N-hop 遍历（< 10ms）
entity, _ := client.GetEntity(ctx, &anrp.GetEntityRequest{
    Id:            "entity-transformer",
    RelationDepth: 2,
    RelationTypes:  []string{"invented_by", "is_type_of"},
})
// entity.Relations:
//   Transformer --invented_by--> Google Brain
//   Transformer --is_type_of--> Neural Architecture
//   Neural Architecture --related_to--> Attention Mechanism
```

**MCP 方式**（Agent 自动发现 vela-find）：

```json
{
  "tool": "vela-find",
  "arguments": {
    "query": "Transformer 和 Attention 的关系",
    "mode": "HYBRID",
    "top_k": 5
  }
}
```

**引擎级 vs 框架级**：

| 维度 | Vela (Go 引擎级) | LightRAG (Python 框架层) |
|------|-----------------|------------------------|
| N-hop 延迟 | < 10ms | 100ms+ |
| 并发安全 | Go 原生 | GIL 限制 |
| 嵌入成本 | 单 binary | Python 运行时 |

---

### 场景 4：5 分钟快速体验

**问题**：想快速验证知识编译效果，不想搭 ES/Infinity，不想花 LLM 费用。

**Vela 方案**：

```go
// 1. 使用 Memory Adapter，零依赖
cfg := config.DefaultConfig()  // 默认 memory adapter
server := vela.NewServer(cfg)

// 2. 写入文档，不走 Enrich（零 LLM 成本）
client.Ingest(ctx, &anrp.IngestRequest{
    Collection: "test",
    Documents:  testDocs,
    AutoEmbed:  false,
})

// 3. 立即可检索
resp, _ := client.Search(ctx, &anrp.SearchRequest{
    Query: "test query",
    Mode:  anrp.SEARCH_MODE_HYBRID,
    TopK:  5,
})

// 4. 按需开启编译
client.TriggerCompile(ctx, &anrp.TriggerCompileRequest{
    Collection: "test",
    Options: &anrp.CompileOptions{
        ExtractEntities: true,
    },
})
```

---

### 场景 5：Skill 集成到 Agent 平台

**问题**：Agent 平台需要声明式的工具定义，不想写集成代码。

**Vela 方案**：

```yaml
# skill/vela-knowledge-query.yaml
name: vela-knowledge-query
description: Query compiled knowledge and entity relationships
tools:
  - vela-store
  - vela-find
  - vela-compile
parameters:
  collection:
    type: string
    description: Target knowledge collection
```

Agent 平台加载 Skill 后，Agent 自动获得 `vela-store`、`vela-find`、`vela-compile` 三个工具，无需任何额外代码。

---

## 三、使用方式

### 3.1 安装

```bash
# Docker 一键启动（ES + Vela）
docker compose up -d

# 或本地编译
git clone https://github.com/your-org/vela.git
cd vela
make build
./vela serve --config config/vela.yaml
```

### 3.2 配置

```yaml
# config/vela.yaml
server:
  grpc_port: 50051
  http_port: 8080

storage:
  adapter: elasticsearch    # memory | elasticsearch | infinity
  elasticsearch:
    addresses: ["http://localhost:9200"]
    index_prefix: "vela_"

search:
  default_mode: HYBRID
  rrf_k: 60
  top_k: 10

compile:
  enabled: true
  enrich_pass:
    extract_entities: true
    conflict_strategy: MERGE
    concept_source_threshold: 2
  llm:
    provider: openai
    model: gpt-4o-mini

mcp:
  enabled: true
  transport: stdio       # stdio | sse | http
  tools:
    - vela-store
    - vela-find
    - vela-compile

entity_graph:
  max_hops: 2
  persistence: sqlite    # sqlite | memory-only
  sqlite_path: ./vela_entities.db
```

### 3.3 REST 调用（一等公民）

```bash
# 写入文档
curl -X POST http://localhost:8080/v1/ingest \
  -H "Content-Type: application/json" \
  -d '{"collection": "docs", "documents": [{"id": "1", "content": "..."}], "source": "wiki", "auto_embed": true}'

# 触发编译
curl -X POST http://localhost:8080/v1/compile \
  -H "Content-Type: application/json" \
  -d '{"collection": "docs", "options": {"extract_entities": true, "conflict_strategy": "MERGE"}}'

# 搜索编译产物
curl -X POST http://localhost:8080/v1/search \
  -H "Content-Type: application/json" \
  -d '{"query": "machine learning", "mode": "HYBRID", "top_k": 10}'

# 查询实体 + 2 跳关系
curl http://localhost:8080/v1/entities/entity-transformer?relation_depth=2
```

### 3.4 MCP 调用（AI Agent）

```json
// MCP stdio transport
{
  "jsonrpc": "2.0",
  "method": "tools/call",
  "params": {
    "name": "vela-compile",
    "arguments": {
      "collection": "docs",
      "extract_entities": true,
      "conflict_strategy": "MERGE"
    }
  }
}
```

### 3.5 gRPC 调用（高性能场景）

```go
import anrp "github.com/vela-search/vela/pkg/api/anrp/v1"

conn, _ := grpc.Dial("localhost:50051", grpc.WithInsecure())
client := anrp.NewSearchServiceClient(conn)

resp, _ := client.Search(ctx, &anrp.SearchRequest{
    Query: "machine learning tutorial",
    Mode:  anrp.SEARCH_MODE_HYBRID,
    TopK:  10,
})
```

### 3.6 典型接入流程

```
Step 1: 启动 Vela
  docker compose up -d          # ES + Vela

Step 2: 写入数据
  client.Ingest(collection, docs, source, auto_embed=true)

Step 3: 立即可检索（零编译成本）
  client.Search(query, mode=HYBRID)

Step 4: 按需编译（开启知识增强）
  client.TriggerCompile(collection, options)

Step 5: 编译后查询（更准、更省）
  client.Search(query, mode=HYBRID)  # 查询编译产物

Step 6: (可选) 实体关系查询
  client.GetEntity(entity_id, relation_depth=2)
```

---

## 四、从其他引擎迁移

### 从 Elasticsearch 迁移

| ES 操作 | Vela 对应 | 说明 |
|---------|----------|------|
| `_search` + `retriever.rrf` | `Search(mode=HYBRID)` | Vela 内部调 ES |
| `_bulk` 写入 | `Ingest(auto_embed=true)` | Vela 代理写入 ES |
| 编译知识 | **Vela 独有** | ES 做不到 |
| 实体图遍历 | **Vela 独有** | ES 做不到 |

### 从 LightRAG 迁移

| LightRAG 操作 | Vela 对应 | 说明 |
|--------------|----------|------|
| `insert()` | `Ingest()` + `TriggerCompile()` | Vela 做编译+图 |
| `query()` | `Search()` | Vela 延迟更低（Go vs Python） |
| NetworkX 图 | 内置 Entity Graph | 引擎级，< 10ms N-hop |

### 从 RAGFlow 迁移

| RAGFlow 操作 | Vela 对应 | 说明 |
|-------------|----------|------|
| 文档解析+分块 | (上游处理) | RAGFlow 做，Vela 接收分块结果 |
| 检索 | `Search()` | Vela 做编译后检索 |
| 知识编译 | **Vela 独有** | RAGFlow 做不到 |
| 实体图遍历 | **Vela 独有** | RAGFlow 只有 keyword |
