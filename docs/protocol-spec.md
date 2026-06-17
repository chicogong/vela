# ANRP v0.1 协议规范

> AI-Native Retrieval Protocol — AI 原生检索协议

## 概述

ANRP 定义了可编译检索引擎的标准接口。Vela 通过 ANRP 暴露知识编译、实体图谱、检索适配三层能力。

设计参考：gRPC（RPC 协议标准）、MCP（工具调用标准）、OpenTelemetry（多语言 SDK）。

## 协议版本

- **v0.1** (Phase 0) — Search + Ingest + Entity + Compile 基础接口

## 传输协议

- **REST**（一等公民）：开发者主入口，curl 即可调试
- **MCP**（一等公民）：AI Agent 自主发现和调用，stdio/SSE/HTTP transport
- **gRPC**（辅助）：微服务间调用、批量操作

## 服务定义

### 1. SearchService — 统一检索入口

| 方法 | 请求 | 响应 | 说明 |
|------|------|------|------|
| `Search` | `SearchRequest` | `SearchResponse` | 检索编译产物或原始文档 |
| `Suggest` | `SuggestRequest` | `SuggestResponse` | 补全/建议 |

**SearchRequest 关键字段**：

| 字段 | 类型 | 说明 |
|------|------|------|
| `query` | string | 查询文本 |
| `collections` | repeated string | 目标集合（可跨集合搜索）|
| `mode` | SearchMode | HYBRID / BM25 / KNN |
| `top_k` | int32 | 最大结果数 |
| `filters` | repeated Filter | 过滤条件 |
| `reranker` | RerankerType | 重排器类型 |
| `rrf_k` | int32 | RRF rank constant（默认 60）|
| `candidates_per_strategy` | int32 | 每个 Strategy 的候选数 |
| `min_score` | double | 最低相关度阈值 |
| `include_content` | bool | 结果是否包含文档内容 |
| `include_highlights` | bool | 结果是否包含高亮 |
| `query_embedding` | repeated float | 预计算查询向量（可选）|

**SearchMode 枚举**：

| 值 | 说明 |
|----|------|
| `SEARCH_MODE_HYBRID` | BM25 + kNN + RRF 融合（默认）|
| `SEARCH_MODE_BM25` | 仅关键词检索 |
| `SEARCH_MODE_KNN` | 仅向量检索 |

**RerankerType 枚举**：

| 值 | 说明 |
|----|------|
| `RERANKER_TYPE_NONE` | 不重排 |
| `RERANKER_TYPE_CROSS_ENCODER` | 交叉编码器 |
| `RERANKER_TYPE_LLM` | LLM 打分重排 |

### 2. IngestService — 数据写入管理

| 方法 | 请求 | 响应 | 说明 |
|------|------|------|------|
| `Ingest` | `IngestRequest` | `IngestResponse` | 写入文档 |
| `Delete` | `DeleteRequest` | `DeleteResponse` | 删除文档 |

**IngestRequest 关键字段**：

| 字段 | 类型 | 说明 |
|------|------|------|
| `collection` | string | 目标集合 |
| `documents` | repeated Document | 文档列表 |
| `auto_embed` | bool | 服务端自动计算向量 |
| `embedding_model` | string | 向量模型名 |
| `upsert` | bool | 存在则更新 |
| `source` | string | 来源标识（多源追踪）|

**Document 消息**：

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | string | 唯一 ID |
| `content` | string | 文本内容 |
| `embedding` | repeated float | 预计算向量 |
| `metadata` | map<string, string> | 元数据 |
| `source` | string | 来源标识（可覆盖 IngestRequest 级别）|

### 3. EntityService — 实体图查询

| 方法 | 请求 | 响应 | 说明 |
|------|------|------|------|
| `QueryEntities` | `EntityQuery` | `EntityQueryResponse` | 按条件查询实体 |
| `GetEntity` | `GetEntityRequest` | `GetEntityResponse` | 获取单个实体 + N 跳关系 |

**EntityQuery 关键字段**：

| 字段 | 类型 | 说明 |
|------|------|------|
| `collection` | string | 目标集合 |
| `type` | EntityType | 实体类型过滤 |
| `name_prefix` | string | 名称前缀匹配 |
| `min_confidence` | double | 最低置信度 |
| `min_source_count` | int32 | 最低来源数（概念阈值）|

**EntityType 枚举**：ENTITY_TYPE_PERSON / CONCEPT / EVENT / LOCATION / ORGANIZATION

**GetEntityRequest 关键字段**：

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | string | 实体 ID |
| `include_relations` | bool | 是否包含关系 |
| `relation_depth` | int32 | 关系遍历深度（默认 2，最大 5）|
| `relation_types` | repeated string | 关系类型过滤 |

### 4. CompileService — 知识编译

| 方法 | 请求 | 响应 | 说明 |
|------|------|------|------|
| `GetStatus` | `CompileStatusRequest` | `CompileStatus` | 获取编译状态 |
| `TriggerCompile` | `TriggerCompileRequest` | `TriggerCompileResponse` | 触发编译 |

**CompileOptions 关键字段**：

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `enable_enrich` | bool | true | 是否运行 Enrich Pass（实体提取+冲突处理）|
| `llm_model` | string | — | Enrich 使用的 LLM 模型 |
| `entity_confidence_threshold` | double | 0.7 | 实体置信度阈值（0-1）|
| `concept_source_threshold` | int32 | 2 | 概念阈值（≥N 来源才创建概念页）|
| `conflict_strategy` | ConflictStrategy | MERGE | 冲突策略 |
| `max_relation_depth` | int32 | 3 | 编译时实体图遍历最大深度 |

**CompilePhase 枚举**（3-Pass）：

| 值 | 说明 |
|----|------|
| `COMPILE_PHASE_INGEST` | 归一化 + 分块 + 去重 |
| `COMPILE_PHASE_ENRICH` | 实体/关系提取 + 冲突处理（可选）|
| `COMPILE_PHASE_INDEX` | 编译产物写入检索后端 |

**ConflictStrategy 枚举**：

| 值 | 说明 |
|----|------|
| `CONFLICT_STRATEGY_MERGE` | 相同事实合并 |
| `CONFLICT_STRATEGY_KEEP_BOTH` | 不同但不矛盾则双保留 |
| `CONFLICT_STRATEGY_FLAG` | 直接矛盾则标记等人工仲裁 |

## MCP Tool 定义

Vela 通过 MCP Server 暴露四个工具：

### vela-store

写入文档到 Vela。

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| collection | string | 是 | 目标集合 |
| documents | array | 是 | 文档列表 |
| source | string | 否 | 来源标识 |
| auto_embed | boolean | 否 | 是否自动计算向量 |

### vela-find

查询编译产物。

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| query | string | 是 | 查询文本 |
| mode | string | 否 | hybrid/bm25/knn，默认 hybrid |
| top_k | integer | 否 | 最大结果数，默认 10 |
| filters | object | 否 | 过滤条件 |

### vela-compile

触发知识编译。

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| collection | string | 是 | 目标集合 |
| enable_enrich | boolean | 否 | 是否运行 Enrich Pass，默认 true |
| conflict_strategy | string | 否 | merge/keep_both/flag，默认 merge |
| full_recompile | boolean | 否 | 是否全量重编译，默认 false |

### vela-compile-status

查询编译任务状态。

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| job_id | string | 是 | 编译任务 ID |

## 公共类型

### Filter

```protobuf
message Filter {
  string field = 1;
  FilterOp op = 2;
  string value = 3;
}
```

支持的操作符：EQ / NEQ / GT / GTE / LT / LTE / IN / CONTAINS

### ErrorDetail

```protobuf
message ErrorDetail {
  string code = 1;
  string message = 2;
  map<string, string> details = 3;
}
```

## 版本兼容策略

- 遵循 [SemVer](https://semver.org/)
- Protobuf package 包含主版本号：`anrp.v1`
- 不兼容变更递增主版本号
- 新增可选字段为兼容变更
