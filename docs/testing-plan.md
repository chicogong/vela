# Vela 测试与验证计划

---

## 一、测试策略总览

```
┌─────────────────────────────────────────────────┐
│              E2E 验收测试                        │  编译+检索+图谱端到端
├─────────────────────────────────────────────────┤
│              集成测试                            │  REST + MCP + gRPC + Adapter
├─────────────────────────────────────────────────┤
│              基准测试 (Benchmark)                │  编译质量/延迟/吞吐
├─────────────────────────────────────────────────┤
│              单元测试                            │  3-Pass / Entity Graph / RRF
└─────────────────────────────────────────────────┘
```

---

## 二、单元测试

### 2.1 知识编译（L3）

| 模块 | 测试要点 | 方法 |
|------|---------|------|
| **IngestPass** | 归一化、分块、去重、空内容拒绝 | Memory Adapter |
| **EnrichPass** | 实体提取、关系提取、消歧、冲突处理 | Mock LLM |
| **IndexPass** | 编译产物写入可检索、增量索引 | Memory Adapter |
| **ConflictStrategy** | MERGE / KEEP_BOTH / FLAG 三类 | 直接验证 |
| **ConceptThreshold** | ≥N 来源才创建概念页 | 构造多源数据 |

**关键测试用例**：

```go
// 编译后查询质量提升
func TestCompilationQuality(t *testing.T) {
    // 1. 写入文档
    ingestResp, _ := client.Ingest(ctx, &anrp.IngestRequest{
        Collection: "test",
        Documents:  testDocs,
    })
    
    // 2. 编译前检索
    beforeResp, _ := client.Search(ctx, &anrp.SearchRequest{
        Query: "公司报销流程",
        Mode:  anrp.SEARCH_MODE_HYBRID,
        TopK:  10,
    })
    
    // 3. 触发编译
    client.TriggerCompile(ctx, &anrp.TriggerCompileRequest{
        Collection: "test",
        Options: &anrp.CompileOptions{
            ExtractEntities: true,
            ConflictStrategy: anrp.CONFLICT_STRATEGY_MERGE,
        },
    })
    
    // 4. 编译后检索
    afterResp, _ := client.Search(ctx, &anrp.SearchRequest{
        Query: "公司报销流程",
        Mode:  anrp.SEARCH_MODE_HYBRID,
        TopK:  10,
    })
    
    // 编译后 NDCG 应高于编译前
    assert.Greater(t, ndcg(afterResp), ndcg(beforeResp))
}

// 冲突处理：完全一致→合并
func TestConflictMerge(t *testing.T) {
    // 写入3个来源的相同信息
    ingest("wiki", "巴黎是法国首都")
    ingest("feishu", "巴黎是法国首都")
    ingest("confluence", "巴黎是法国首都")
    
    compile(conflict_strategy=MERGE)
    
    // 编译产物应该只有1条，不是3条
    entities := queryEntities(type="fact")
    assert.Len(t, entities, 1)
    assert.Equal(t, 3, entities[0].SourceCount)
}

// Enrich 可选：跳过 Enrich 也能检索
func TestEnrichOptional(t *testing.T) {
    ingest(docs)
    
    // 不触发编译，直接检索
    resp, _ := client.Search(ctx, searchReq)
    assert.NotEmpty(t, resp.Results)  // 纯检索也能用
}
```

### 2.2 实体图谱（L2）

| 模块 | 测试要点 |
|------|---------|
| **AddEntity** | 去重、置信度更新 |
| **AddRelation** | 有向关系、反向关系 |
| **Neighbors** | 0 跳=自身、1 跳=直连、2 跳=间连、孤立实体 |
| **QueryEntities** | 类型过滤、置信度阈值、来源数过滤 |
| **Persistence** | 写入 SQLite → 重启 → 图恢复 |
| **MaxHops** | 超过 4 跳拒绝或截断 |

```go
// N-hop 遍历延迟
func TestNhopLatency(t *testing.T) {
    // 构建 1000 实体 + 5000 关系的图
    graph := buildTestGraph(1000, 5000)
    
    start := time.Now()
    neighbors := graph.Neighbors("entity-1", 2, nil)
    elapsed := time.Since(start)
    
    assert.Less(t, elapsed, 10*time.Millisecond)  // < 10ms
    assert.NotEmpty(t, neighbors)
}

// 持久化：重启后图恢复
func TestGraphPersistence(t *testing.T) {
    graph := NewGraph(sqlitePath)
    graph.AddEntity(ctx, entity1)
    graph.AddRelation(ctx, relation1)
    graph.Close()
    
    // 重新加载
    graph2 := NewGraph(sqlitePath)
    entity, _ := graph2.GetEntity(ctx, "entity-1")
    assert.NotNil(t, entity)
}
```

### 2.3 检索适配（L1）

| 模块 | 测试要点 | 方法 |
|------|---------|------|
| **BM25Strategy** | 关键词匹配、无匹配空结果 | Memory Adapter |
| **KNNStrategy** | 余弦相似度、零向量 | Memory Adapter |
| **RRF Fusion** | 双路融合、单路降级、k 值影响 | 直接验证公式 |
| **Mode 切换** | HYBRID 走双路、BM25 只走 BM25 | Mock Strategy |
| **Reranker** | NoopReranker 不变序 | Mock |

### 2.4 覆盖率目标

| 模块 | 目标覆盖率 |
|------|----------|
| compile/ | ≥ 80% |
| entity/ | ≥ 85% |
| search/ | ≥ 80% |
| adapter/memory/ | ≥ 90% |
| adapter/elasticsearch/ | ≥ 70% |
| mcp/ | ≥ 80% |

---

## 三、集成测试

### 3.1 REST API 端到端

```go
func TestRESTCompileSearchE2E(t *testing.T) {
    // 1. 写入
    body := `{"collection":"test","documents":[{"id":"1","content":"Machine learning is AI"}],"source":"wiki","auto_embed":true}`
    resp := httptest.Post("/v1/ingest", body)
    assert.Equal(t, 200, resp.StatusCode)

    // 2. 编译
    body = `{"collection":"test","options":{"extract_entities":true,"conflict_strategy":"MERGE"}}`
    resp = httptest.Post("/v1/compile", body)
    assert.Equal(t, 200, resp.StatusCode)

    // 3. 搜索编译产物
    body = `{"query":"artificial intelligence","mode":"HYBRID","top_k":5}`
    resp = httptest.Post("/v1/search", body)
    assert.Equal(t, 200, resp.StatusCode)
}
```

### 3.2 MCP Server 集成

```go
func TestMCPServerIntegration(t *testing.T) {
    server := mcp.NewTestServer(t)
    defer server.Close()

    // 测试 vela-store
    result := server.CallTool("vela-store", map[string]interface{}{
        "collection": "test",
        "documents":  []map[string]string{{"id": "1", "content": "hello"}},
        "source":     "test",
    })
    assert.True(t, result.Success)

    // 测试 vela-compile
    result = server.CallTool("vela-compile", map[string]interface{}{
        "collection":       "test",
        "extract_entities": true,
    })
    assert.True(t, result.Success)

    // 测试 vela-find
    result = server.CallTool("vela-find", map[string]interface{}{
        "query": "hello",
        "mode":  "HYBRID",
        "top_k": 5,
    })
    assert.True(t, result.Success)
    assert.NotEmpty(t, result.Results)
}
```

### 3.3 Adapter 集成

| Adapter | 测试方式 | 说明 |
|---------|---------|------|
| **Memory** | 纯内存 | 单元测试覆盖 |
| **Elasticsearch** | Testcontainers ES 8.14 | Docker 内启动真实 ES |
| **Infinity** | Testcontainers Infinity | Phase 1 后 |

---

## 四、基准测试 (Benchmark)

### 4.1 编译质量基准

**核心指标**：编译后 vs 编译前的查询质量对比

| 指标 | 编译前 | 编译后目标 | 说明 |
|------|--------|----------|------|
| Recall@10 | 60-70% | ≥ 75% | 编译产物更完整 |
| NDCG@10 | 55-65% | ≥ 70% | 编译产物排序更好 |
| Token 成本/query | ~$0.05 | ~$0.001 | 50x 降低 |

**测试数据集**：

| 数据集 | 文档数 | 查询数 | 说明 |
|--------|-------|--------|------|
| BEIR-SCIDOCS | 25K | 1K | 学术文档 |
| 自建中文知识库 | 10K | 200 | 中文 RAG 场景 |
| 自建多源冲突集 | 5K | 100 | 冲突处理验证 |

### 4.2 延迟基准

| 场景 | 目标 | 说明 |
|------|------|------|
| 编译后 HYBRID 搜索 p99 | < 50ms | Memory Adapter, 10K docs |
| N-hop 2 跳遍历 p99 | < 10ms | 10K 实体, 50K 关系 |
| N-hop 3 跳遍历 p99 | < 30ms | 10K 实体, 50K 关系 |
| Enrich Pass (50 docs) | < 30s | 含 LLM 调用 |
| Ingest Pass (1000 docs) | < 5s | 纯归一化+分块 |

### 4.3 编译成本基准

| 操作 | 文档数 | LLM 调用次数 | 预估成本 |
|------|--------|------------|---------|
| Ingest Pass | 1000 | 0 | $0 |
| Enrich Pass (extract) | 1000 | ~200 | $0.5-2 |
| Enrich Pass (extract+disambiguate) | 1000 | ~300 | $1-5 |
| 全量编译 | 1000 | ~500 | $2-8 |
| 增量编译 (100 new docs) | 100 | ~50 | $0.2-0.5 |

### 4.4 图谱规模基准

| 实体数 | 关系数 | 2-hop p99 | 内存占用 | 说明 |
|--------|--------|----------|---------|------|
| 1K | 5K | < 2ms | ~5MB | 小型知识库 |
| 10K | 50K | < 10ms | ~50MB | 中型知识库 |
| 100K | 500K | < 50ms | ~500MB | 大型知识库 |
| 1M | 5M | 待测 | ~5GB | 需要分片（Phase 2） |

---

## 五、评测框架

### 5.1 编译质量评测集

```yaml
# eval/compile-dataset.yaml
name: vela-compile-eval-v1

scenarios:
  - name: "单源知识库"
    docs: 1000
    sources: 1
    queries:
      - query: "公司报销流程"
        relevant_docs: ["doc-reimbursement-1", "doc-reimbursement-2"]
        difficulty: easy

  - name: "多源冲突"
    docs: 1000
    sources: 3
    queries:
      - query: "iPhone 15 上市时间"
        relevant_docs: ["news-iphone15-global", "news-iphone15-china"]
        difficulty: medium
        expect_conflict: DIFFERENT_BUT_NOT_CONTRADICTORY

  - name: "实体关系推理"
    docs: 500
    sources: 2
    queries:
      - query: "Transformer 和 Attention 的关系"
        relevant_entities: ["entity-transformer", "entity-attention"]
        difficulty: hard
        expect_hops: 2
```

### 5.2 自动评测脚本

```bash
# 运行评测
vela eval --dataset eval/compile-dataset.yaml --endpoint localhost:8080

# 输出
# Scenario: "单源知识库" → recall@10: 0.82, ndcg@10: 0.79
# Scenario: "多源冲突"  → conflict_accuracy: 0.91
# Scenario: "实体关系"  → hop_recall: 0.75, latency_p99: 8ms
```

### 5.3 回归检测

- NDCG 下降 >5% 阻塞发布
- N-hop 延迟 p99 超过 15ms 触告警
- 编译成本上升 >30% 触告警

---

## 六、Phase 0 测试计划

### 必须通过（阻塞发布）

| # | 测试 | 验收标准 |
|---|------|---------|
| 1 | 单元测试全部通过 | 覆盖率 ≥ 80% |
| 2 | 3-Pass 编译 E2E | Ingest→Enrich→Index 完整流程 |
| 3 | 编译前后质量对比 | 编译后 NDCG ≥ 编译前 |
| 4 | Enrich 可选验证 | 跳过 Enrich 也能检索 |
| 5 | 实体图 N-hop | 2 跳 < 10ms, 结果正确 |
| 6 | 实体图持久化 | 写入→重启→恢复 |
| 7 | REST API E2E | Ingest + Compile + Search 全链路 |
| 8 | MCP Server E2E | vela-store + vela-compile + vela-find |
| 9 | ES Adapter 集成 | 搜索结果与 Memory Adapter 一致 |
| 10 | Mode 切换 | HYBRID/BM25/KNN 策略正确选择 |
| 11 | Docker 启动 | `docker compose up` 一键可用 |

### 基准数据（不阻塞，但需采集）

| 指标 | Phase 0 目标 |
|------|-------------|
| 编译后 HYBRID p99 (Memory, 10K) | < 50ms |
| N-hop 2 跳 p99 (10K 实体) | < 10ms |
| Enrich Pass (50 docs) | < 30s |
| 编译成本 (1000 docs) | < $10 |

### 不在 Phase 0 测试范围

- 增量编译（Phase 1）
- Infinity Adapter（Phase 1）
- LLM Reranker（Phase 2）
- Agent Gateway（Phase 3）
- 1M 实体图谱（Phase 2）
- 压力测试 / 24h 稳定性（Phase 1+）
