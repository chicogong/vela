# 搜索/检索引擎 API 设计深度对比分析

> 研究范围：Elasticsearch 8.14+、Qdrant、Milvus、Weaviate、Vespa、Meilisearch
> 重点关注：实际请求/响应结构、字段名、嵌套关系、混合搜索支持

---

## 1. Elasticsearch 8.14+ Retriever API

### 1.1 核心设计：Retriever Tree（检索器树）

Elasticsearch 8.14 引入 Retriever 抽象（8.16 GA），将多阶段检索管线编码为**树形结构**，在单个 `_search` 调用中完成。

**检索器类型体系：**

```
Retriever (oneof)
├── First-stage (叶子节点)
│   ├── standard  — 传统 query DSL (match, term, bool...)
│   └── knn       — kNN 向量搜索
├── Compound (组合节点)
│   ├── rrf       — 倒数排名融合
│   ├── linear    — 加权归一化求和
│   ├── pinned    — 置顶指定文档
│   ├── rule      — 查询规则引擎
│   └── rescorer  — 重排序
└── Reranker (重排节点)
    ├── text_similarity_reranker — 交叉编码器重排
    └── diversify (preview)      — MMR 多样性去重
```

### 1.2 实际 Hybrid Search 请求体（BM25 + kNN + RRF）

```json
POST /my-index/_search
{
  "retriever": {
    "rrf": {
      "retrievers": [
        {
          "standard": {
            "query": {
              "match": {
                "content": {
                  "query": "rollback runbook for v3.2 deployment"
                }
              }
            }
          }
        },
        {
          "knn": {
            "field": "content_vector",
            "query_vector": [0.12, -0.45, 0.33, ...],
            "k": 50,
            "num_candidates": 100
          }
        }
      ],
      "rank_constant": 60,
      "rank_window_size": 100
    }
  },
  "size": 10,
  "_source": false,
  "fields": ["content"]
}
```

### 1.3 三路混合（BM25 + kNN + Semantic Sparse）

```json
POST /my-index/_search
{
  "retriever": {
    "rrf": {
      "retrievers": [
        {
          "standard": {
            "query": {
              "match": {
                "text": {
                  "query": "snowy mountain"
                }
              }
            }
          }
        },
        {
          "knn": {
            "field": "image_vector",
            "query_vector": [0.01, 0.3, -0.4],
            "k": 10,
            "num_candidates": 100
          }
        },
        {
          "standard": {
            "query": {
              "semantic": {
                "field": "semantic_text",
                "query": "snowy mountain"
              }
            }
          }
        }
      ],
      "rank_window_size": 50,
      "rank_constant": 60
    }
  }
}
```

### 1.4 Linear Retriever（加权融合）

```json
{
  "retriever": {
    "linear": {
      "retrievers": [
        {
          "standard": {
            "query": { "match": { "title": "space exploration" } }
          },
          "weight": 0.6
        },
        {
          "knn": {
            "field": "embedding",
            "query_vector": [0.1, 0.2, ...],
            "k": 10,
            "num_candidates": 100
          },
          "weight": 0.4
        }
      ]
    }
  }
}
```

### 1.5 kNN Retriever 字段详解

| 字段 | 类型 | 说明 |
|------|------|------|
| `field` | string | 向量字段名 |
| `query_vector` | float[] | 查询向量 |
| `k` | int | 返回的近邻数 |
| `num_candidates` | int | HNSW 候选数 |
| `similarity` | float | 最低相似度阈值 |
| `filter` | object | 前置过滤 |

---

## 2. Qdrant gRPC & REST API

### 2.1 数据模型：Collection → Point → Payload + Vectors

```
Collection
├── Point
│   ├── id: PointId (uint64 | uuid string)
│   ├── payload: map<string, Value>  (类似 JSON 对象)
│   └── vectors: Vectors
│       ├── vector: float[]           (单向量)
│       └── vectors: map<string, float[]>  (命名多向量)
└── Collection Config
    ├── vector_params: map<string, VectorParams>
    │   ├── size: uint64
    │   ├── distance: Cosine | Euclid | Dot
    │   ├── hnsw_config: HnswConfigDiff
    │   └── quantization_config: QuantizationConfig
    ├── optimizer_config: OptimizersConfigDiff
    └── wal_config: WalConfigDiff
```

### 2.2 gRPC Points Service 定义

```protobuf
service Points {
  // CRUD
  rpc Upsert(UpsertPoints) returns (PointsOperationResponse);
  rpc Delete(DeletePoints) returns (PointsOperationResponse);
  rpc Get(GetPoints) returns (GetResponse);
  rpc UpdateVectors(UpdatePointVectors) returns (PointsOperationResponse);
  rpc DeleteVectors(DeletePointVectors) returns (PointsOperationResponse);

  // 搜索
  rpc Search(SearchPoints) returns (SearchResponse);
  rpc SearchBatch(SearchBatchPoints) returns (SearchBatchResponse);
  rpc SearchGroups(SearchPointGroups) returns (SearchGroupsResponse);

  // 通用查询 API (v1.10+)
  rpc Query(QueryPoints) returns (QueryResponse);
  rpc QueryBatch(QueryBatchPoints) returns (QueryBatchResponse);
  rpc QueryGroups(QueryPointGroups) returns (QueryGroupsResponse);

  // 推荐/发现
  rpc Recommend(RecommendPoints) returns (RecommendResponse);
  rpc Discover(DiscoverPoints) returns (DiscoverResponse);

  // 遍历
  rpc Scroll(ScrollPoints) returns (ScrollResponse);
  rpc Count(CountPoints) returns (CountResponse);

  // Payload 管理
  rpc SetPayload(SetPayloadPoints) returns (PointsOperationResponse);
  rpc OverwritePayload(SetPayloadPoints) returns (PointsOperationResponse);
  rpc DeletePayload(DeletePayloadPoints) returns (PointsOperationResponse);
  rpc ClearPayload(ClearPayloadPoints) returns (PointsOperationResponse);

  // 索引管理
  rpc CreateFieldIndex(CreateFieldIndexCollection) returns (PointsOperationResponse);
  rpc DeleteFieldIndex(DeleteFieldIndexCollection) returns (PointsOperationResponse);
}
```

### 2.3 核心消息类型

**PointStruct（Upsert 的数据结构）：**
```protobuf
message PointStruct {
  PointId id = 1;
  map<string, Value> payload = 2;    // 灵活的 KV payload
  Vectors vectors = 3;               // oneof: vector | vectors
}

message Vectors {
  oneof vectors_options {
    Vector vector = 1;                     // 单向量 float[]
    map<string, Vector> vectors = 2;       // 命名多向量
  }
}

message PointId {
  oneof point_id_options {
    uint64 num = 1;      // 数字 ID
    string uuid = 2;     // UUID 字符串
  }
}
```

**UpsertPoints：**
```protobuf
message UpsertPoints {
  string collection_name = 1;
  bool wait = 2;
  repeated PointStruct points = 3;
  WriteOrdering ordering = 4;
  ShardKeySelector shard_key_selector = 5;
}
```

**SearchPoints：**
```protobuf
message SearchPoints {
  string collection_name = 1;
  VectorInput vector = 2;               // 查询向量
  Filter filter = 3;                      // 过滤条件
  uint64 limit = 4;                       // 返回数量上限
  uint64 offset = 5;                       // 偏移量
  WithPayloadSelector with_payload = 6;
  SearchParams params = 7;                // HNSW 参数
  float score_threshold = 8;
  WithVectorsSelector with_vectors = 9;
  ReadConsistency read_consistency = 10;
  string using = 11;                      // 使用的向量名
  LookupLocation lookup_from = 12;
  ShardKeySelector shard_key_selector = 13;
  uint64 timeout = 14;
}
```

### 2.4 Query API — 通用查询（v1.10+，支持多阶段/混合搜索）

**QueryPoints（核心消息）：**
```protobuf
message QueryPoints {
  string collection_name = 1;
  repeated PrefetchQuery prefetch = 2;    // 预取子查询
  Query query = 3;                        // 主查询
  string using = 4;
  Filter filter = 5;
  SearchParams params = 6;
  float score_threshold = 7;
  uint64 limit = 8;
  uint64 offset = 9;
  WithVectorsSelector with_vectors = 10;
  WithPayloadSelector with_payload = 11;
  ReadConsistency read_consistency = 12;
  ShardKeySelector shard_key_selector = 13;
  LookupLocation lookup_from = 14;
  uint64 timeout = 15;
}

message Query {
  oneof variant {
    VectorInput nearest = 1;     // 向量近邻搜索
    RecommendInput recommend = 2; // 推荐
    DiscoverInput discover = 3;   // 发现
    ContextInput context = 4;     // 上下文
    OrderBy order_by = 5;         // 按字段排序
    Fusion fusion = 6;            // 结果融合 (RRF 等)
    Sample sample = 7;            // 随机采样
    Formula formula = 8;          // 公式打分
  }
}

message PrefetchQuery {
  repeated PrefetchQuery prefetch = 1;   // 递归预取！
  Query query = 2;
  string using = 3;
  Filter filter = 4;
  SearchParams params = 5;
  float score_threshold = 6;
  uint64 limit = 7;
  LookupLocation lookup_from = 8;
}
```

### 2.5 REST API 实际请求示例

**Upsert（REST）：**
```json
PUT /collections/test_collection/points?wait=true
{
  "points": [
    {
      "id": 1,
      "vector": [0.05, 0.61, 0.76, 0.74],
      "payload": {
        "city": "Berlin",
        "price": 1.99
      }
    }
  ]
}
```

**Search（REST）：**
```json
POST /collections/test_collection/points/search
{
  "vector": [0.2, 0.1, 0.9, 0.7],
  "filter": {
    "must": [
      { "key": "city", "match": { "value": "London" } }
    ]
  },
  "limit": 3,
  "with_payload": true
}
```

**Hybrid Search via Query API（REST）：**
```json
POST /collections/test_collection/points/query
{
  "prefetch": [
    {
      "query": {
        "nearest": [0.2, 0.1, 0.9, 0.7]
      },
      "limit": 20
    },
    {
      "query": {
        "order_by": "popularity"
      },
      "limit": 20
    }
  ],
  "query": {
    "fusion": "rrf"
  },
  "limit": 10
}
```

**Scroll（REST）：**
```json
POST /collections/test_collection/points/scroll
{
  "limit": 100,
  "offset": "50",
  "with_payload": { "include": ["city", "price"] },
  "filter": {
    "must": [
      { "key": "price", "range": { "gte": 1.0 } }
    ]
  }
}
```

---

## 3. Milvus gRPC API

### 3.1 MilvusService 接口定义

```protobuf
service MilvusService {
  // Collection 管理
  rpc CreateCollection(CreateCollectionRequest) returns (common.Status);
  rpc DropCollection(DropCollectionRequest) returns (common.Status);
  rpc HasCollection(HasCollectionRequest) returns (BoolResponse);
  rpc DescribeCollection(DescribeCollectionRequest) returns (DescribeCollectionResponse);
  rpc LoadCollection(LoadCollectionRequest) returns (common.Status);
  rpc ReleaseCollection(ReleaseCollectionRequest) returns (common.Status);
  rpc GetCollectionStatistics(GetCollectionStatisticsRequest) returns (GetCollectionStatisticsResponse);
  rpc ShowCollections(ShowCollectionsRequest) returns (ShowCollectionsResponse);

  // Partition 管理
  rpc CreatePartition(CreatePartitionRequest) returns (common.Status);
  rpc DropPartition(DropPartitionRequest) returns (common.Status);
  rpc HasPartition(HasPartitionRequest) returns (BoolResponse);
  rpc ShowPartitions(ShowPartitionsRequest) returns (ShowPartitionsResponse);

  // 数据操作
  rpc Insert(InsertRequest) returns (InsertResponse);
  rpc Delete(DeleteRequest) returns (DeleteResponse);
  rpc Upsert(UpsertRequest) returns (UpsertResponse);

  // 查询 & 搜索
  rpc Search(SearchRequest) returns (SearchResults);
  rpc Flush(FlushRequest) returns (FlushResponse);
  rpc Query(QueryRequest) returns (QueryResults);
  rpc GetFlushState(GetFlushStateRequest) returns (GetFlushStateResponse);

  // 索引管理
  rpc CreateIndex(CreateIndexRequest) returns (common.Status);
  rpc DescribeIndex(DescribeIndexRequest) returns (DescribeIndexResponse);
  rpc DropIndex(DropIndexRequest) returns (common.Status);

  // 其他...
}
```

### 3.2 核心消息类型

**CreateCollectionRequest：**
```protobuf
message CreateCollectionRequest {
  common.MsgBase base = 1;
  string db_name = 2;
  string collection_name = 3;
  bytes schema = 4;  // 序列化的 CollectionSchema
}

message CollectionSchema {
  string name = 1;
  string description = 2;
  bool autoID = 3;
  repeated FieldSchema fields = 4;
}

message FieldSchema {
  int64 fieldID = 1;
  string name = 2;
  bool is_primary_key = 3;
  string description = 4;
  DataType data_type = 5;
  repeated common.KeyValuePair type_params = 6;   // 如 dim=768
  repeated common.KeyValuePair index_params = 7;
}

enum DataType {
  Bool = 1;
  Int8 = 2;
  Int16 = 3;
  Int32 = 4;
  Int64 = 5;
  Float = 10;
  Double = 11;
  String = 20;
  VarChar = 21;
  Array = 22;
  JSON = 23;
  FloatVector = 100;
  BinaryVector = 101;
  Float16Vector = 102;
  BFloat16Vector = 103;
  SparseFloatVector = 104;
}
```

**InsertRequest：**
```protobuf
message InsertRequest {
  common.MsgBase base = 1;
  string db_name = 2;
  string collection_name = 3;
  string partition_name = 4;
  repeated common.Blob row_data = 5;   // 序列化的行数据
  repeated uint32 hash_keys = 6;
}

message Blob {
  bytes value = 1;
}

message InsertResponse {
  common.Status status = 1;
  int64 rowID_begin = 2;
  int64 rowID_end = 3;
}
```

**SearchRequest（Proxy 层）：**
```protobuf
message SearchRequest {
  common.MsgBase base = 1;
  string db_name = 2;
  string collection_name = 3;
  repeated string partition_names = 4;
  string dsl = 5;                        // 过滤表达式
  bytes placeholder_group = 6;           // 序列化的查询向量
}
```

### 3.3 Milvus REST API 实际请求示例（v2.x）

**Create Collection（REST）：**
```json
POST /v2/vectordb/collections/create
{
  "collectionName": "article_vector",
  "dimension": 768,
  "metricType": "COSINE",
  "idType": "Int64",
  "autoId": false
}
```

**Insert（REST）：**
```json
POST /v2/vectordb/entities/insert
{
  "collectionName": "article_vector",
  "data": [
    {
      "id": 1,
      "vector": [0.1, 0.2, 0.3, ...],
      "title": "Introduction to AI",
      "status": "published",
      "pv": 5000
    }
  ]
}
```

**Search（REST）：**
```json
POST /v2/vectordb/entities/search
{
  "collectionName": "article_vector",
  "data": [[0.1, 0.2, 0.3, ...]],
  "annsField": "vector",
  "limit": 5,
  "filter": "status == 'published' && pv > 1000",
  "outputFields": ["title", "status", "pv"],
  "searchParams": {
    "metric_type": "COSINE",
    "radius": 0.5,
    "range_filter": 0.8
  }
}
```

**Query（标量查询，REST）：**
```json
POST /v2/vectordb/entities/query
{
  "collectionName": "article_vector",
  "filter": "status == 'published' && pv > 1000",
  "outputFields": ["title", "status", "pv"],
  "limit": 10
}
```

---

## 4. Weaviate GraphQL API

### 4.1 GraphQL Schema 结构

Weaviate 的搜索完全通过 GraphQL 的 `Get` 查询实现，搜索算子作为 Collection 级别的参数传入。

**搜索算子体系：**

```
Get { Collection(
  <search_operator>    ← 同级只能用一个
  where: {}            ← 标量过滤
  limit: N
  offset: N
  after: "cursor"
) { ... } }
```

**搜索算子列表：**

| 算子 | 类型 | 说明 |
|------|------|------|
| `nearText` | 向量 | 文本→向量（需 vectorizer 模块） |
| `nearVector` | 向量 | 直接传入向量 |
| `nearObject` | 向量 | 基于已有对象 ID |
| `nearImage` | 向量 | 图像→向量（需 multi2vec-clip） |
| `bm25` | 关键词 | BM25 全文检索 (v1.18+) |
| `hybrid` | 混合 | BM25 + 向量融合 (v1.18+) |

### 4.2 nearText 查询

```graphql
{
  Get {
    Article(
      nearText: {
        concepts: ["人工智能", "深度学习"]
        distance: 0.6
        moveTo: {
          concepts: ["技术教程"]
          force: 0.8
        }
        moveAwayFrom: {
          concepts: ["金融"]
          force: 0.45
        }
      }
      limit: 5
    ) {
      title
      content
      _additional {
        certainty
        distance
        vector
      }
    }
  }
}
```

### 4.3 nearVector 查询

```graphql
{
  Get {
    Article(
      nearVector: {
        vector: [0.1, 0.2, 0.3, 0.4]
        distance: 0.3
      }
      limit: 3
    ) {
      title
      url
      _additional {
        certainty
        distance
      }
    }
  }
}
```

### 4.4 hybrid 查询（混合搜索，核心）

```graphql
{
  Get {
    JeopardyQuestion(
      limit: 3
      hybrid: {
        query: "food"
        alpha: 0.25
        fusionType: rankedFusion
        properties: ["question"]
        bm25SearchOperator: {
          operator: Or
          minimumOrTokensMatch: 2
        }
      }
    ) {
      question
      answer
      _additional {
        score
        explainScore
      }
    }
  }
}
```

**hybrid 算子参数详解：**

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `query` | string | 是 | 搜索查询文本 |
| `alpha` | float | 否 | 权重：0=纯BM25, 1=纯向量, 默认0.75 |
| `vector` | [float] | 否 | 自定义查询向量 |
| `properties` | [string] | 否 | BM25 搜索范围限制 |
| `fusionType` | string | 否 | `rankedFusion`(默认) 或 `relativeScoreFusion` |
| `bm25SearchOperator` | object | 否 | BM25 匹配策略 (v1.31+) |

### 4.5 bm25 查询

```graphql
{
  Get {
    Article(
      bm25: {
        query: "machine learning"
        properties: ["title", "content"]
      }
      limit: 10
    ) {
      title
      _additional {
        score
      }
    }
  }
}
```

### 4.6 混合搜索 + 过滤

```graphql
{
  Get {
    Article(
      hybrid: {
        query: "artificial intelligence"
        alpha: 0.5
      }
      where: {
        path: ["publishDate"]
        operator: GreaterThan
        valueDate: "2023-01-01"
      }
      limit: 5
    ) {
      title
      content
      _additional {
        score
        certainty
      }
    }
  }
}
```

---

## 5. Vespa Query API

### 5.1 核心设计：YQL + Ranking Profile

Vespa 的查询分为两个阶段：
1. **匹配阶段**：YQL 语句决定哪些文档进入候选集
2. **排序阶段**：Ranking Profile 决定文档最终分数

### 5.2 Schema 定义（含 Ranking Profile）

```
schema doc {
    document doc {
        field title type string {
            indexing: index | summary
            index: enable-bm25
        }
        field text type string {
            indexing: index | summary
            index: enable-bm25
        }
    }

    fieldset default {
        fields: title, text
    }

    field embedding type tensor<bfloat16>(v[384]) {
        indexing: input title." ".input text | embed | attribute
        attribute {
            distance-metric: angular
        }
    }

    rank-profile hybrid {
        inputs {
            query(e) tensor<bfloat16>(v[384])
        }
        first-phase {
            expression: closeness(field, embedding) * (1 + (bm25(title) + bm25(text)))
        }
        match-features: bm25(title) bm25(text) closeness(field, embedding)
    }

    rank-profile hybrid-rrf inherits hybrid {
        function bm25_score() {
            expression: bm25(title) + bm25(text)
        }
        global-phase {
            rerank-count: 100
            expression: reciprocal_rank(bm25_score) + reciprocal_rank(cosine)
        }
    }

    rank-profile hybrid-linear-normalize inherits hybrid {
        global-phase {
            rerank-count: 100
            expression: normalize_linear(bm25_score) + normalize_linear(cosine)
        }
    }
}
```

### 5.3 YQL 语法（混合搜索）

**OR 模式（稀疏 OR 密集）：**
```sql
select * from doc where
  default contains ({targetHits:10}text(@user-query))
  or ({targetHits:10}nearestNeighbor(embedding, e))
```

**AND 模式（必须同时命中）：**
```sql
select * from doc where
  default contains ({targetHits:10}text(@user-query))
  and ({targetHits:10}nearestNeighbor(embedding, e))
```

**RANK 模式（仅密集检索，稀疏仅用于排序特征）：**
```sql
select * from doc where
  rank(
    ({targetHits:10}nearestNeighbor(embedding, e)),
    ({targetHits:10}userInput(@user-query))
  )
```

**RANK 反向（仅稀疏检索，密集仅用于排序特征）：**
```sql
select * from doc where
  rank(
    ({targetHits:10}userInput(@user-query)),
    ({targetHits:10}nearestNeighbor(embedding, e))
  )
```

### 5.4 实际 JSON 查询请求体

```json
POST /search/
{
  "yql": "select * from doc where default contains ({targetHits:100}text(@user-query)) or ({targetHits:10}nearestNeighbor(embedding, e))",
  "user-query": "Do Cholesterol Statin Drugs Cause Breast Cancer?",
  "ranking.profile": "hybrid",
  "ranking.features.query(e)": "embed(@user-query)",
  "hits": 10,
  "offset": 0,
  "timeout": "500ms",
  "language": "en"
}
```

**多向量字段混合查询：**
```json
{
  "yql": "select * from wiki where userQuery() or ({targetHits:1}nearestNeighbor(paragraph_embeddings, q))",
  "query": "what does 24 mean in the context of railways",
  "ranking.profile": "hybrid",
  "input.query(q)": "embed(@query)",
  "hits": 5
}
```

### 5.5 Ranking Profile 核心语法

```
rank-profile <name> [inherits <parent>] {
    inputs {                          // 查询侧张量输入
        query(<name>) tensor<type>
    }
    function <name>() {              // 自定义函数
        expression: <expr>
    }
    first-phase {                     // 第一阶段排序（百万级候选）
        expression: <expr>
    }
    second-phase {                    // 第二阶段排序（rerank-count 候选）
        rerank-count: N
        expression: <expr>
    }
    global-phase {                    // 全局排序（跨分片合并后）
        rerank-count: N
        expression: <expr>
    }
    match-features: <feature_list>    // 调试特征
}
```

**内置排序函数：**

| 函数 | 说明 |
|------|------|
| `closeness(field, embedding)` | 向量相似度 (1/distance) |
| `distance(field, embedding)` | 向量距离 |
| `cos(distance(field, embedding))` | 余弦相似度 |
| `bm25(field)` | BM25 分数 |
| `reciprocal_rank(feature)` | 倒数排名 |
| `normalize_linear(feature)` | 线性归一化 |
| `attribute(name)` | 属性值 |
| `query(name)` | 查询输入 |

---

## 6. Meilisearch REST API

### 6.1 核心设计：极简 REST + 声明式配置

Meilisearch 是最简洁的 API 设计，所有操作通过 REST 端点完成，搜索参数平铺在请求体中。

### 6.2 索引设置 API

```json
PATCH /indexes/movies/settings
{
  "rankingRules": [
    "words",
    "typo",
    "proximity",
    "attribute",
    "sort",
    "exactness",
    "release_date:desc",
    "rank:desc"
  ],
  "distinctAttribute": "movie_id",
  "searchableAttributes": ["title", "overview", "genres"],
  "displayedAttributes": ["title", "overview", "genres", "release_date"],
  "filterableAttributes": ["genres", "director", "release_year"],
  "sortableAttributes": ["title", "release_date"],
  "stopWords": ["the", "a", "an"],
  "synonyms": {
    "wolverine": ["xmen", "logan"],
    "logan": ["wolverine"]
  },
  "typoTolerance": {
    "minWordSizeForTypos": {
      "oneTypo": 8,
      "twoTypos": 10
    },
    "disableOnAttributes": ["title"]
  },
  "pagination": { "maxTotalHits": 5000 },
  "faceting": { "maxValuesPerFacet": 200 }
}
```

### 6.3 完整搜索请求体

```json
POST /indexes/movies/search
{
  "q": "science fiction",
  "offset": 0,
  "limit": 20,
  "page": null,
  "hitsPerPage": null,
  "filter": "release_year >= 2020 AND rating > 7",
  "sort": ["rating:desc", "release_date:desc"],
  "facets": ["genres", "release_year"],
  "distinct": null,
  "attributesToRetrieve": ["title", "overview", "rating"],
  "attributesToCrop": ["overview:50"],
  "cropLength": 10,
  "cropMarker": "…",
  "attributesToHighlight": ["title", "overview"],
  "highlightPreTag": "<mark>",
  "highlightPostTag": "</mark>",
  "showMatchesPosition": false,
  "matchingStrategy": "last",
  "attributesToSearchOn": ["title", "overview"],
  "rankingScoreThreshold": 0.5,
  "showRankingScore": false,
  "showRankingScoreDetails": false,
  "locales": ["en"],
  "hybrid": {
    "embedder": "default",
    "semanticRatio": 0.5
  },
  "vector": [0.1, 0.2, 0.3],
  "retrieveVectors": false
}
```

### 6.4 混合搜索请求

```json
POST /indexes/movies/search
{
  "q": "space exploration movie",
  "hybrid": {
    "embedder": "default",
    "semanticRatio": 0.7
  },
  "filter": "genres = Sci-Fi",
  "sort": ["rating:desc"],
  "facets": ["genres"],
  "attributesToSearchOn": ["title", "overview"],
  "matchingStrategy": "frequency",
  "rankingScoreThreshold": 0.5,
  "limit": 20
}
```

### 6.5 纯向量搜索

```json
POST /indexes/products/search
{
  "q": "",
  "vector": [0.12, -0.34, 0.56, 0.78],
  "hybrid": {
    "embedder": "image_embedder"
  },
  "filter": "category = 'electronics'",
  "attributesToRetrieve": ["name", "description", "price"],
  "limit": 5,
  "retrieveVectors": true
}
```

### 6.6 多索引联合搜索（multi-search）

```json
POST /multi-search
{
  "federation": {},
  "queries": [
    {
      "indexUid": "products",
      "q": "red running shoes",
      "hybrid": { "embedder": "text", "semanticRatio": 0.0 },
      "federationOptions": { "weight": 1.0 }
    },
    {
      "indexUid": "products",
      "q": "red running shoes",
      "hybrid": { "embedder": "text", "semanticRatio": 1.0 },
      "federationOptions": { "weight": 0.8 }
    },
    {
      "indexUid": "products",
      "media": { "image": "https://example.com/red-sneaker.jpg" },
      "hybrid": { "embedder": "image", "semanticRatio": 1.0 },
      "federationOptions": { "weight": 0.5 }
    }
  ]
}
```

### 6.7 搜索参数完整字段表

| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `q` | string | "" | 搜索查询 |
| `offset` | int | 0 | 偏移量 |
| `limit` | int | 20 | 返回数量 |
| `page` | int | null | 页码（与 hitsPerPage 配合） |
| `hitsPerPage` | int | null | 每页结果数 |
| `filter` | string/string[] | null | 过滤表达式 |
| `sort` | string[] | null | 排序规则 |
| `facets` | string[] | null | 分面字段 |
| `distinct` | string | null | 去重属性 |
| `attributesToRetrieve` | string[] | ["*"] | 返回字段 |
| `attributesToCrop` | string[] | null | 裁剪字段 |
| `cropLength` | int | 10 | 裁剪长度 |
| `cropMarker` | string | "…" | 裁剪标记 |
| `attributesToHighlight` | string[] | null | 高亮字段 |
| `highlightPreTag` | string | "\<em\>" | 高亮前标签 |
| `highlightPostTag` | string | "\</em\>" | 高亮后标签 |
| `showMatchesPosition` | bool | false | 显示匹配位置 |
| `matchingStrategy` | string | "last" | 匹配策略：last/all/frequency |
| `attributesToSearchOn` | string[] | ["*"] | 搜索范围限制 |
| `rankingScoreThreshold` | float | null | 最低排名分数 |
| `showRankingScore` | bool | false | 显示排名分数 |
| `showRankingScoreDetails` | bool | false | 显示排名分数详情 |
| `hybrid` | object | null | 混合搜索配置 |
| `vector` | float[] | null | 自定义查询向量 |
| `retrieveVectors` | bool | false | 返回向量数据 |
| `locales` | string[] | null | 查询语言 |

---

## 7. 对比分析

### 7.1 数据模型对比

| 引擎 | 核心实体 | ID 类型 | 向量支持 | Payload/Metadata | Schema 模式 |
|------|---------|---------|---------|-----------------|-------------|
| **Elasticsearch** | Index → Document | _id (string) | dense_vector, sparse_vector | _source (JSON) | 映射（Mapping，可动态） |
| **Qdrant** | Collection → Point | uint64 / UUID | 单向量 / 命名多向量 | payload (map<string, Value>) | 显式创建 + 动态 payload |
| **Milvus** | Collection → Entity | Int64 / VarChar | Float/Binary/FP16/BF16/Sparse | 标量字段（强类型） | 强类型 Schema（FieldSchema） |
| **Weaviate** | Class → Object | UUID | 单向量（命名向量支持） | Properties (JSON-like) | GraphQL Schema（类定义） |
| **Vespa** | Schema → Document | id (string) | tensor（任意维度/类型） | 字段（强类型 + tensor） | Application Package（.sd 文件） |
| **Meilisearch** | Index → Document | 主键（可配置） | 单向量（embedder 配置） | 文档字段（动态） | 设置 API（声明式） |

### 7.2 搜索 API 设计模式对比

| 维度 | Elasticsearch | Qdrant | Milvus | Weaviate | Vespa | Meilisearch |
|------|-------------|--------|--------|----------|-------|------------|
| **协议** | REST | REST + gRPC | REST + gRPC | REST + GraphQL | REST (JSON) | REST |
| **搜索范式** | 声明式 JSON DSL | 命令式 JSON/Proto | 命令式 Proto/REST | GraphQL 查询 | YQL + 参数 | 扁平 JSON 参数 |
| **混合搜索** | Retriever 树（RRF/Linear） | Prefetch + Fusion | 不原生支持 | hybrid 算子 | YQL OR/AND/RANK + Rank Profile | hybrid 参数 |
| **融合算法** | RRF, Linear | RRF, 样本排序 | — | rankedFusion, relativeScoreFusion | reciprocal_rank, normalize_linear | semanticRatio 权重 |
| **过滤语法** | query DSL (bool, term...) | Filter (must/should/must_not) | 表达式字符串 | GraphQL where | YQL contains/in/range | 字符串/数组表达式 |
| **排序控制** | retriever + rescorer | score_threshold + Fusion | search_params | GraphQL limit + score | 三阶段 ranking profile | rankingRules + sort |

### 7.3 各引擎独特设计

| 引擎 | 独特之处 |
|------|---------|
| **Elasticsearch** | Retriever 树可任意嵌套组合，支持 RRF/Linear/Pinned/Rule/Diversify 等多种复合检索器；Retriever 作为一等概念，与 query/knn 解耦 |
| **Qdrant** | Query API 的 PrefetchQuery 递归结构支持任意深度的多阶段检索；Fusion 查询类型（RRF）作为 Query variant 之一；同时支持 REST 和 gRPC 双协议 |
| **Milvus** | 强类型 Schema（DataType 枚举含 FloatVector/BinaryVector/FP16/BF16/Sparse）；gRPC 用 serialized bytes 传递 schema 和向量；insert 是列式存储模型 |
| **Weaviate** | 唯一使用 GraphQL 的引擎；nearText 的 moveTo/moveAwayFrom 支持语义空间导航；hybrid 的 alpha 参数是连续权重而非离散选择 |
| **Vespa** | 最强的排序控制力：三阶段排序（match → first-phase → second-phase/global-phase）；YQL 是类 SQL 语言；支持 ColBERT MaxSim 等高级张量运算；ranking profile 可继承 |
| **Meilisearch** | 最简洁的 API：扁平 JSON 参数、开箱即用；matchingStrategy（last/all/frequency）是独特的查询放松策略；multi-search federation 跨索引加权融合 |

### 7.4 共同模式

1. **Collection/Index → Document/Point/Entity** 二层实体模型
2. **向量字段 + 标量字段** 共存于同一实体
3. **过滤 → 检索 → 排序** 三阶段管线
4. **BM25 + kNN 混合** 是标准搜索模式
5. **RRF** 是最普遍的融合算法
6. **距离/相似度阈值** 作为结果质量控制手段

---

## 8. 统一 API 设计建议

基于以上分析，设计一个融合各引擎最佳实践的统一检索 API。

### 8.1 数据模型

```protobuf
// 统一数据模型
message Collection {
  string name = 1;
  Schema schema = 2;
  CollectionConfig config = 3;
}

message Schema {
  repeated FieldDef fields = 1;
  string primary_key = 2;
  bool auto_id = 3;
}

message FieldDef {
  string name = 1;
  FieldType field_type = 2;        // Scalar | DenseVector | SparseVector | Tensor
  ScalarType scalar_type = 3;      // Int64, String, Bool, Float, JSON...
  VectorConfig vector_config = 4;   // dim, metric, index_type
  bool filterable = 5;
  bool sortable = 6;
  bool searchable = 7;             // BM25 全文搜索
}

enum FieldType {
  SCALAR = 0;
  DENSE_VECTOR = 1;
  SPARSE_VECTOR = 2;
  TENSOR = 3;
}

message VectorConfig {
  int32 dimension = 1;
  DistanceMetric metric = 2;       // Cosine, Euclid, Dot, Angular
  IndexType index_type = 3;         // HNSW, IVF_FLAT, IVF_PQ, DISKANN
  Quantization quantization = 4;    // None, FP16, BF16, Int8, Product
}

message Point {
  string id = 1;                    // 统一用字符串 ID（兼容数字和 UUID）
  map<string, Value> payload = 2;  // 灵活 payload
  map<string, Vector> vectors = 3; // 命名多向量
}
```

### 8.2 统一搜索请求

```json
POST /v1/collections/{collection}/search
{
  // === 检索阶段 ===
  "retrieval": {
    "strategy": "hybrid",
    "branches": [
      {
        "type": "knn",
        "field": "embedding",
        "query_vector": [0.1, 0.2, 0.3, ...],
        "top_k": 50,
        "candidates": 200,
        "metric": "cosine"
      },
      {
        "type": "bm25",
        "fields": ["title", "content"],
        "query": "snowy mountain"
      },
      {
        "type": "sparse_vector",
        "field": "sparse_embedding",
        "query": "snowy mountain"
      }
    ],
    "fusion": {
      "method": "rrf",
      "rank_constant": 60,
      "window_size": 100
    }
  },

  // === 过滤阶段 ===
  "filter": {
    "must": [
      { "field": "status", "op": "eq", "value": "published" },
      { "field": "year", "op": "gte", "value": 2020 }
    ],
    "should": [
      { "field": "category", "op": "in", "value": ["tech", "science"] }
    ]
  },

  // === 排序阶段 ===
  "ranking": {
    "profile": "hybrid",
    "phases": [
      {
        "expression": "closeness(field, embedding) * (1 + bm25(title) + bm25(content))",
        "scope": "first"
      },
      {
        "expression": "reciprocal_rank(bm25_score) + reciprocal_rank(cosine)",
        "scope": "global",
        "rerank_count": 100
      }
    ]
  },

  // === 控制参数 ===
  "limit": 10,
  "offset": 0,
  "score_threshold": 0.5,
  "include": ["title", "content", "year"],
  "highlight": {
    "fields": ["title", "content"],
    "pre_tag": "<mark>",
    "post_tag": "</mark>"
  },
  "facets": ["category", "year"],
  "sort": ["year:desc"]
}
```

### 8.3 设计原则总结

| 设计原则 | 来源 | 说明 |
|---------|------|------|
| **检索器树/分支组合** | Elasticsearch + Qdrant | 检索策略可组合、可嵌套，不限于单次查询 |
| **命名多向量** | Qdrant | 一个实体支持多个命名向量，适配多模态 |
| **强类型 + 灵活 Payload** | Milvus + Qdrant | Schema 强类型保证，payload 灵活扩展 |
| **GraphQL 搜索算子** | Weaviate | 搜索算子作为查询参数，而非端点路径 |
| **多阶段排序 + Profile 继承** | Vespa | match → first-phase → global-phase，profile 可继承 |
| **扁平常用参数** | Meilisearch | 80% 场景只需 q + filter + limit |
| **双协议** | Qdrant + Milvus | REST 易用，gRPC 高性能 |

### 8.4 简化模式（面向 80% 场景）

```json
POST /v1/collections/{collection}/search
{
  "q": "snowy mountain",
  "mode": "hybrid",       // keyword | semantic | hybrid
  "alpha": 0.5,           // BM25 vs 向量权重
  "filter": "year >= 2020",
  "limit": 10,
  "include": ["title", "content"]
}
```

这覆盖了 Meilisearch 的简洁性和 Elasticsearch/Qdrant 的组合能力，同时保留了 Vespa 的排序控制力和 Weaviate 的搜索算子概念。
