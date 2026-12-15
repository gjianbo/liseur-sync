# Markdown 图书同步开发 TODO

当前状态：方案待落实，各开发任务尚未开始。身份、数据和同步规则以 [Markdown 同步方案](markdown-books.md) 为准。本文用于领取任务、登记验证结果和判断里程碑能否交付。

## 能实现到什么程度

| 交付点 | A、B 两台手机上能用的功能 | 交付边界 |
| --- | --- | --- |
| M1 可传书 | A 上传书架上的原书，B 下载并离线阅读。目录、封面、图片、代码、表格、Mermaid 和数学公式正常，现有书架记录继续可用 | 位置、阅读状态和标注此时仍保存在本机 |
| M2 可续读 | 同版本精确到段落，双向同步当前点、最远进度、手动阅读状态和会话时长。断网后可补传 | 锚点无法确认时回退到章节内进度。精确定位以同一 bundle 版本为验收范围 |
| M3 手机端首版完成 | 两台手机双向同步高亮、带位置的段落笔记、书签，支持修改、删除、断网重试和同版本重下恢复 | 全书笔记、跨版本自动继承、OPDS/KOReader 和服务端全文索引另立任务 |
| W1 Web 只读 | 浏览器能从书架进入章节，查看目录、正文、图片和技术富文本 | 单独排期。Web 端修改位置、标注和正文另行决策 |

M3 是手机版的交付线。手机上的搜索、字典、翻译和 AI 操作继续沿用现有阅读器。本期同步书籍及阅读数据，这些工具的账号配置、缓存和历史记录沿用现状。M2 的跨库恢复和 M3 的离线编辑冲突需要各自通过双手机验证，分别估时和验收。

## 看板

| 里程碑 | 状态 | 依赖 | 验收记录 |
| --- | --- | --- | --- |
| D0 跨仓契约和样本 | 待开始 | — | 待登记 |
| M1 上传、编目、下载和绑定 | 代码完成（M1-06 需真机） | D0 | 见 M1-01 至 M1-05 |
| M2 位置、状态和时长 | 代码完成（M2-01 至 M2-06；真机联调待做） | M1 | 见 M2-01 至 M2-06 |
| M3 高亮、笔记和书签 | 待开始 | M2 | 待登记 |
| W1 Web 只读 | 独立排期 | M1 已验证的 bundle | 待登记 |

领取任务时，在对应任务后登记负责人和 Issue 或 PR。状态用「待开始 / 进行中 / 阻塞 / 已验收」。勾选任务时附上实际验证记录。超出当前范围的事项统一放在文末；会改变互操作行为的决定同步回写方案。

## D0 · 固定跨仓契约

- [ ] **D0-01 · Bundle v1 字节契约**（两仓）。固定清单结构、路径编码和大小写规则、源树指纹的字节拼接方式、ZIP 元信息、章节链接与资源重写规则。固定样本覆盖 A 导出和 B 手工导入的指纹对齐，沿用 `bookRoot()` 下实际落盘的范围与现有 `fingerprint(root)` 算法。确定大小限制，记录两本实际技术书的体积。完成标准：手机导出的固定样本可被服务端校验，重复导出 SHA 相同，服务端与手机对同一份包的章节顺序一致。
- [ ] **D0-02 · 固定成功与失败样本**（两仓）。准备最小可读 bundle、带中文路径和跨章链接的包、普通 GitBook ZIP、含重复路径或越界引用的包，并记录每个样本的预期结果。使用现有测试目录放置小样本，大书用于手工验收。
- [ ] **D0-03 · 固定身份与兼容矩阵**（两仓）。列出同 SHA、不同 SHA、同名 EPUB、B 已导入同源书、目录重建、旧客户端和旧服务端的预期结果。定下能力探测或已知错误的回退路径，并约定上传 `200/201/202` 的恢复方式。完成标准：先确定同账号 work 的取证规则，再实现两端绑定。

## M1 · 书籍往返

D0-01 完成后，服务端校验链和 Android 导出链可以分别开发，在上传、下载和绑定处合流。

- [x] **M1-01 · Bundle 校验与编目**（服务端，`internal/gitbook/`、`internal/content/`）。扫描和上传共用校验器，限制实际解压字节数，检查清单、路径、资源和封面，并写正确媒体类型。完成标准：非 bundle 和校验失败的 ZIP 跳过并计入 `Skipped`。Markdown 分支避开 EPUB 按文件名编目的容错，坏包不会留下目录记录，正常 bundle 在普通目录可扫描。
  - 实现：`internal/gitbook`（manifest v1 契约 + 校验器：逐条目 drain 实际字节、压缩比、路径逃逸、条目/单条目/总量上限）与 `internal/content/gitbook.go`（`observeBundle`、`readObservedBook` 三态分派、`placeFile`/`reusePlacedFile`）。非 bundle 由 `readObservedBook` 报「不是出版物」，pass 里 `report.Skipped++` 且不动 `complete`。
  - 验证：`internal/gitbook` 15 例（13 个形状拒绝）；`internal/content` 6 例（含原名腾空、编号副本复用；同摘要重传只留一个文件）；`go test -race ./internal/gitbook/ ./internal/api/` 通过。
- [x] **M1-02 · 上传、下载和 resolve**（服务端，`internal/api/`、`internal/workident/`）。接入上传放置和原字节下载。把 `spooled.sha` 传入 `content.Upload.SHA256`，依次检查有界命名候选并复用同摘要文件，保留 reconcile 与放置后的 `CatalogBookByDigest` 复查。对 Markdown 使用精确身份，覆盖显式 resolve 与上传自动绑定。保留文件夹权限，在 OPDS 与 KOReader 入口过滤该媒体类型。同步更新 OpenAPI 和接入说明。完成标准：已编目时重传原字节返回 `200` 和原目录 ID。仍未编目或首次响应丢失时重传也不产生编号副本。补测原文件在编号路径且原名变空、同名但内容不同两种情形。同名 EPUB 不会合并，跨账号越权访问失败。
  - 实现：`internal/api/uploadbundle.go`（按 `.zip` 名分派校验器、499/422/500 分流）、`internal/api/bundleentry.go`（类型判定 + OPDS 过滤）、`internal/workident/bundle.go`（bundle 只出 `sha256` 别名，不出 `ta:`）；下载保持原字节与 `application/octet-stream`；浏览器阅读器对该类型答 `415`。
  - 验证：`internal/api` 4 例（编目媒体类型与标题、非 bundle 拒绝且不留文件、下载字节一致、202 重传只留一个文件）；`internal/content` 覆盖原名腾空与内容不同两种情形；`internal/workident` 2 例（bundle 无 ta、EPUB 仍有 ta）。
  - 未覆盖：PostgreSQL 未在本机跑（本机无该库），需在部署环境跑 `LISEUR_PG_TEST_DSN=… go test ./internal/store/... ./internal/api/`；服务端暂不抽取 bundle 封面（`cover_url` 走占位），留给 W1-01。
- [x] **M1-03 · Android 快照导出**（Android，`data/markdown/`）。从 Room 的 `md_chapter.html` 读取已提交的章节 HTML，逐章写入包内文件。通过章节表将 `md://c_xxx` 改成规范源路径，保留片段锚点并建立资源映射。再收集实际落盘的源树和引用资源，按固定规则导出并持久化 bundle 和 SHA。确认 Markdown 代码、公式和 Mermaid 源标记完整。完成标准：同一快照重复导出字节一致，重试使用原文件。
  - 实现：`data/markdown/MdBundle.kt`（契约常量、manifest 手写序列化、`sourceFingerprint`、`rewriteLinks`/`restoreLinks`、`parseManifest`）与 `MdBundleExporter.kt`（`MdBundleWriter` 纯函数 + exporter）。manifest 用 `StringBuilder` 手写而非 `JSONObject`，因为 Android 的实现保插入序、JVM 的实现不保，而字节可复现不能依赖容器的遍历顺序。ZIP 条目按路径排序、固定 1980 时间戳、无 comment/extra、钉住压缩级别。导出落在 `filesDir/md/bundles/<bookId>.zip`，重试发同一份字节。`md_book` 加 `source_fingerprint`（v3→v4 迁移，不回填），导入器改为调用同一份 `MdBundle.sourceFingerprint`，删掉原来的私有副本。
  - 验证：`MdBundleWriterTest` 7 例（两次导出字节相同、manifest 路径全部在包内、章节链接不再含本地 id、封面复用/外置两种情况、无封面时省略字段、`bookRootOf` 两种树形）；`MdBundleLinksTest` 7 例（空格、`#`、非 ASCII、已含 `%` 的路径都要双向对称）；`MdBundleFixtureTest` 把真实导出写到 `build/tmp/bundle-fixture.zip`，服务端 `internal/gitbook/testdata/client-bundle.zip` 是它的副本，由 `TestValidateAcceptsTheArchiveTheReaderWrites` 校验 —— 这是唯一能抓住「两端各自自洽却互不相通」的测试（`"version":"1"` 那个 bug 就是这样漏过去的）。
  - 复核修正：章节链接原本把源路径原样写进 `href`，`Chapter 1.md` 这种路径在还原时只能匹配到 `Chapter`，跨章跳转在下载后的书里全部失效。现在导出用 `encodePath`（仅保留 unreserved + `/`）百分号编码，导入按解码后的路径查表并保留未编码的旧链接作为兜底。
- [ ] **M1-04 · Android 下载与导入**（Android，`data/markdown/`、`LiseurSyncCatalogClient`）。校验 SHA 和清单，在暂存目录完成引入后登记书架，按本地 ID 重写链接和资源，导入中断后允许原样重试。完成标准：重复下载只有一条书架记录，已存在的唯一同源副本可绑定，断网后跨章跳转和图片仍可用。
  - 已完成一半（导入侧）：`MdImporter.importBundle()` 解压 → 读清单 → 直接采用包内 HTML（不重新渲染）→ 把 `md://<源路径>` 换回本地章节 id → 资源与封面按包内名字落位 → 删掉 `manifest.json`/`html/`、把 `source/` 改名为 `src/`，使 `rootPath` 与本地导入同构。身份由 `source_fingerprint` 决定：唯一同源副本存在则采纳其 `bookId`（章节 id 随之相同，笔记与位置自动挂回），多个候选取新 id 不猜。
  - 验证：`MdBundleRoundTripTest` 4 例（导出→导入后章节/链接/资源/封面正确且脚手架已清理；二次导入采纳同一 `bookId`；非 bundle 拒绝且不留数据；不支持的 manifest 版本/重复章节被拒）。
  - 网络侧已接：`RemoteBook` 加 `mediaType` 与 `isMarkdownBundle`（引用 `MdBundle.MEDIA_TYPE`，不复制字符串）；目录客户端解析 `media_type`；新增 `data/liseursync/MdBundleFetcher.kt`（三态 Fetched/Refused/Unreachable）与 `MdBundleDownloadWorker.kt`（后台下载→`importBundle`，5xx 重试、4xx 与解析失败不重试，`ExistingWorkPolicy.KEEP` 防重复排队）；`BrowseCatalogRepository.add()` 把 bundle 分流出去（**不建 catalog 行**，否则书架两张卡），事务外排队；`AppContainer` 接线。登记为 `UPSTREAM_EDITS.md` 第 4、5 条。
  - 验证：`MdBundleFetcherTest` 4 例（200 写盘并请求正确路径、404 判 refusal、空 body 判 refusal、服务器不在判 unreachable）。
  - 复核修正：下载改为有上限的写盘（512 MiB，超过按 `Refused(413)` 处理而不是重试），此前是对端决定写多少字节。已知未做：**下载侧不写回绑定**，所以目录里同一本书会被重复列为「未添加」，再点一次会重新下载（幂等，不产生第二本书，只是浪费流量）；要修得给 `md:` 行补 `remoteUuid`，那属于 M2 的 work 绑定，不在 M1 做。
  - 未完成：**书架/详情页的 UI 验收**与「下载中断后原样重试」的用例；`MdBundleDownloadWorker` 未在设备上跑过。
- [ ] **M1-05 · 绑定、恢复与清理**（Android，`WorkResolver`、`LiseurSyncUploadClient`、`RemoteAccountRepository`）。按账号保存本地书、目录 ID、SHA 和 work 的映射，覆盖上传结果丢失、编目延迟、账号 rekey 与退出。完成标准：A 原 `md:` URL 和已有数据保留，B 同账号解析到同一 work，未绑定的书不走标题作者兜底。
  - 已完成一半（上传侧）：`BookUploadWorker.snapshot()` 对 `md:` 书先调 `MdBundleExporter` 生成 bundle，`filenameFor(..., bundle = true)` 给 `.zip`，`BookFingerprint` 的 `partialMd5` 留空（与服务器「bundle 只按 sha256 取证」一致）。`AppContainer` 注册 `mdBundleExporter`。登记在 `docs/UPSTREAM_EDITS.md` 第 3 条。
  - 绑定复用现有机制（无需新表）：`adopt()` 里的 `dao.linkToRemote(url, remoteUuid, …)` 按 `url` 更新，`md:` 行同样适用，所以上传成功后 md 书行就带着目录 `book_id`；章节 id 与书 id 由指纹决定，重装或换设备后仍能重用同一身份。账号 rekey / 退出走的是通用的 `books` 行清理（`link_generation` 递增那一套），不按格式区分。
  - 未完成：**`WorkResolver` 的 Markdown 分派留到 M2** —— `LiseurSyncPositionSync` 里的 `filterNot { it.isMarkdownBook() }` 仍在（按计划 M2 拆）。M1 阶段的含义是：书能上传、能下载、能绑定目录 id，位置仍未同步。账号退出时取消已在队列中的 bundle 下载也尚未实现（worker 启动时会核对账号并丢弃）。
- [ ] **M1-06 · 书籍验收**（两仓）。执行主方案双手机步骤 1–2，并提前验证步骤 8 的同 SHA 恢复和不同 SHA 隔离，以及步骤 9 的目录权限和 EPUB 回归。记录 bundle SHA、两端目录 ID/work ID、样本书与构建版本。M1 保持 Markdown 位置同步过滤。

## M2 · 续读、阅读状态和时长

先完成可重放的接收路径，再开放 Markdown 位置同步。手动状态与会话接入可以在书籍绑定稳定后独立验证。

- [x] **M2-01 · 位置与锚点契约**（Android，`data/markdown/`、`MdWebView`）。定义 locator v1 编解码、按相对路径找章、原锚点验证、重复文本消歧和章节内进度回退。补齐 UTF-8 大小边界与不支持的版本处理。完成标准：两端本地 ID 不同时仍能定位同一段，无法定位时不会误跳到另一个相同段落。
  - 实现：`data/markdown/MdLocator.kt`（`MdLocator` / `MdLocatorQuote` / `MdLocatorCodec`，外加 `MdLocator.chapterIn(chapters)`）。载荷按方案 3.1 的 v1：`type`/`v`/`path`/`anchor`/`chapter_fraction`/`selector`/`quote`。`chapter_fraction` 从已存的 `b:<block>:<fraction>` 锚点解析，`h:` 与选区锚点给 0。`progression()` 是阅读器那条 `(章节下标 + 章内进度) / 章节数` 的唯一实现。
  - 降级顺序（写死在 `refinements`）：丢 `quote.after` → 丢 `before` → 按码点缩短 `highlight`（64/32/16/8）→ 整个 `quote` → `selector`。**`path` 和 `anchor` 永不丢**；连它们都放不下就返回 null，宁可不发也不发一个指向别的章节的路径。
  - `decode` 对 `type != "md"`、`v != 1`、无 `path`、空 `highlight` 的 quote 一律返回 null，交由调用方保留原事件（方案 3.1「未知版本保留原事件」）。
  - 消歧与锚点验证本就存在：`MdWebView.quoteAt` 用 `before + highlight + after` 整段匹配，匹配不到才退到 `highlight` 单独找；`rangeFor` 会验证偏移处确实读得出存下的文字，读不出算未命中。M2-01 只是把「这些话」放进载荷。
  - 验证：`MdLocatorCodecTest` 16 例（v1 往返；数字写成数字；A/B 两台设备章节 id 不同仍解析到同一章；路径不存在返回 null；`v=2`/Readium locator/坏 JSON/无 path 全部拒绝；空 highlight 的 quote 被丢弃；4 KiB 上限下引文被缩短而 path+anchor 完好；emoji 截断不切半个代理对、无替换字符；20 字节上限下返回 null；`progression` 与既有算法一致且越界夹紧；`h:` 锚点不给章节内进度）。
  - 未接线：`MdLocator` 目前没有调用方 —— 出站编码属 M2-03，入站分派属 M2-02/06。**章节内进度回退**（quote 定位失败时 `MD_SCROLL_TO(chapter_fraction)`）也留到 M2-03 一起接，因为 `MdWebView.jump()` 现在拿不到 `MD_GO` 的返回值，需要一次 `MD_GO(a,ref) || MD_SCROLL_TO(f)` 的合成调用。
- [x] **M2-02 · 远端事件持久接收**（Android，`LiseurSyncPositionSync`、`MdDatabase`）。在 Markdown 库独立迁移段新增按账号管理的接收记录和流游标，验证已有 Room 库升级。Markdown 库同事务提交应用结果、待处理记录和游标。书架投影走主库已有接口，完成后回 Markdown 库确认。按本地 `work_id → 书籍` 绑定分派增量与快照。位置流整页读取，首次及 `410` 恢复由 `heads.snapshot_seq` 起步，新绑定 work 单独补种。实现暂存 30 天及每账号容量上限、移除下载和退出账号的清理流程。完成标准：事务边界强停可恢复，首次不回扫历史，绑定第二本书不会跳过第一本增量，暂存清理后可补快照，主库 schema 无变更。
  - 实现：`data/markdown/MdSyncTables.kt`（`md_sync_cursor` / `md_sync_event` / `md_sync_seed` 三张表，按账号；`md_sync_event` 的 `reason` 区分 `unbound` / `pending` / `unsupported`）、`MdSyncStore.kt`（游标 `resumeFrom`/`establish`/`forgetCursor`、`forgetWork`、`forgetAccount`、带种子标记的 `prune`，另有 `MdSyncStream`）、`data/liseursync/MdChanges.kt`（`/v1/changes` 与 `/v1/heads` 的解析、`410` 识别）、`MdPositionReceiver.kt`（`receive`/`drain`/`resyncRequired`/`forgetWork`/`forgetAccount`）。`MdDatabase` 升到 v5，`MIGRATION_4_5` 只建三张新表、**不动任何既有表**，所以主库 `liseur.db` 一行没改。
  - 顺序保证：`receive` 在同一个事务里**先把暂存排空**再应用本页。一本书的旧事件哪怕来自几页之前，也会先落地 —— 否则拿到书之后先应用新的会把人往后拽。某个 work 的旧事件应用失败时，该 work 的新事件只入库不应用（其他书照常同步），这条有专门用例。
  - 幂等：`md_sync_event` 主键 `(account, stream, seq)` + `INSERT OR IGNORE`。一页被重读只可能是上一个事务没提交，所以第二遍不能再覆盖第一遍写下的行。
  - 验证：`MdPositionReceiverTest` 16 例（绑定即应用、未绑定留原样载荷、书到了按序补、第二本书不跳过第一本、事务中抛异常后无游标无行、卡住的 work 不放行新事件、未知版本 locator 保留、无 locator 的位置照常应用、status op 标记、`410` 后游标归零再由 `snapshot_seq` 起步、按容量剪枝、按年龄剪枝、退出账号清空、账号之间互不影响）；`MdChangesReaderTest` 11 例；`MdDatabaseMigrationTest` 新增 1 例（v4→v5 后再校验 schema，书与章节不动、三张表为空）。全量 6859 例 0 失败，`lintPlayDebug` 0 error。
  - 复核修正：`prune` 的早退把「按年龄清理」整条规则挡住了 —— 容量没超就直接返回，一条 30 天没人要的载荷永远不走。现在早退条件里带上最旧一行的 `received_at`，循环的判据也改成「超容量或已过期」。
  - 未接线：这个接收器**还没有调用方**。拉页的网络调用、`/v1/heads` 快照的具体应用（写 `md_progress`）、书架投影都在 M2-03/M2-04；本任务只到「页进来后如何持久化并分派」。`work → 书` 的绑定查询（`byRemoteUuids` + `md:` 前缀）也留给接线时接。
- [x] **M2-03 · 当前点、最远点与出站重试**（Android，`MdReadingState`、`LiseurSyncPositionSync`）。保存可重试的检查点和修订，payload 与 ID 从同一份已存快照得到，接入既有 current、furthest 和种子恢复。完成标准：回翻可同步，最远点保留，ACK 丢失后重传相同 op，新读到的位置不会被远端重放覆盖。
  - 实现：`data/liseursync/MdPositionApply.kt`（入站：按 `path` 找章 → 比 `client_ts` → 写 `md_progress`）、`MdPositionPush.kt`（出站：从已存的 `md_progress` 组装 `SyncOp`）、`data/markdown/MdShelfProjection.kt`（书架投影的唯一实现，`project` 与 `fromStored` 两个入口），`MdPositionReceiver` 增加 `afterCommit` 在上事务提交后投影。`MdReadingState` 里原来内联的那段投影改成调用 `MdShelfProjection.project` —— 两个写入点如果各留一份算术，迟早会就同一章给出不同答案。
  - **不写第二份 wire**：出站直接复用 `SyncOps`（`opIdFor` / `toJson` / `locatorFor` / `formatTime`）。op id 来自 `(device, work, updated_at)`，payload 全部取自已存状态、不读时钟，所以断网后重试是同一个 `op_id` 加同一份 payload，服务端答 `duplicate` 而不是 `conflict`。
  - **locator 收缩而不是丢弃**：`MdLocatorCodec.encode` 默认上限与 `SyncOps.MAX_LOCATOR_BYTES` 都是 16 KiB，超了先缩引文、再丢 selector，`path` 与 `anchor` 保到最后一刻；连路径都放不下才退化成只发 `progression`（`SyncOps.locatorFor` 的行为）。
  - **回翻与最远点**：位置 op 只描述当前点，从不发「最远点」，所以服务端保留的最远进度不会被一次回翻抹掉；书架侧 `peakProgression` 用 `maxOf` 保留。
  - **新读到的位置不被重放覆盖**：入站比较 `md_progress.updated_at` 与事件的 `client_ts`，不更新就只丢弃记录；自己发的 op 从事件流回来时按 `device_id` 直接认领（`deviceKey` 未知时前面的比较同样能挡住）。
  - 验证：`MdPositionApplyTest` 11 例（按路径落章、旧位置不回退、同一事件重放无变化、自己的 op 不重写、章节不存在保留、status 不落地、坏 JSON 收下、无引文只带块、书被删则保留事件、时间不可读不落地、重新导入后仍按路径命中）；`MdPositionPushTest` 9 例（载荷字段、同一位置两次导出 op 与 JSON 完全一致、新位置换 op id、两台设备互不覆盖、无位置/章节消失返回 null、章首无锚点、巨量引文被收缩且 `SyncOps.locatorFor` 仍接受、`fromJson` 能读回）；`MdShelfProjectionTest` 5 例（写入、回翻不降最远点、书架行不在则跳过、`fromStored` 与阅读器同一公式、无位置不投影）；`MdPositionReceiverTest` 17 例（新增 afterCommit 只报真正移动过的书）。全量 6892 例 0 失败，`lintPlayDebug` 0 error。
  - 审核修正（本轮自己复查，两条都会在生产里咬人）：① `client_ts` 解析失败时原来会写 `updated_at = 0`，此后**每个**位置都比它新，读者的地方会被一路覆盖 —— 现在直接不落地；② `md_book` 可能在绑定查询与写入之间被删（两个库，不在同一个事务里），upsert 撞外键会让**整页**回滚、游标永远动不了 —— 现在在同一个事务里先确认 `md_book` 存在，不在就保留事件。
  - 已知交给后续：status op 目前「收下但不落地」（`apply` 返回 true 直接丢），M2-04 才实现状态应用；因为服务端保留每个 work 的最新状态且 `/v1/works/{id}/positions` 会一并返回，一次种子就能补回来。出站只在本地检查点之后调用，避免把刚应用进来的远端位置当成自己的再发一遍。
- [x] **M2-04 · 手动状态与书架**（Android）。复用现有状态 op 与书架状态投影，验证暂停、想读、已读和撤销手动状态。完成标准：设备 B 改状态后 A 可见，位置同步独立，恢复远端位置不把暂停的书重新列入自动续读。
  - 实现：`MdShelfProjection.applyStatus`（写 `finished_override`，**不动位置**：状态 op 带的 progression 只是让载荷完整）；`MdPositionApply` 的 status 分支带同一套 `client_ts` 守卫，未知状态值返回 false 保留原事件。
  - 复用点：`ReadingStatusChoice.override` 就是 `FinishedOverride`，`automatic` 落成 `NONE` 由位置重新决定 —— 与手选状态走的是同一列、同一套派生（`readingStatusFor`），所以暂停的书不会因为远端位置更新被重新列入自动续读。
  - 显式「已读」顺手补了 `finished_at`；**审核时发现原来的守卫照抄了投影那支的 `override == NONE`**，导致显式已读永远不写这个标记 —— 已删掉该条件（投影那支保留是对的：手选的已读不是位置推出来的）。
  - 验证：`MdShelfProjectionTest` 3 例（暂停不改位置、撤销交还位置、已读打标记）+ `MdPositionApplyTest` 3 例（状态落地不进 `md_progress`、旧事件算重放、未知值保留）。
- [x] **M2-05 · 会话与时长**（Android，既有 session upload 路径）。用已绑定 work 上传合规的旧会话和新会话，沿用既有会话 ID。核对重复提交、切换账号、远端位置应用与本地阅读的行为。完成标准：两端实际阅读时长归到同一 work，无重复计时。
  - 实现：**不写新代码** —— 放开 `LiseurSyncPositionSync` 的书目过滤后，Markdown 书进入既有的 `uploadSessions`，`SessionUploads.sessionIdFor(deviceKey, localId)` 的幂等键与 `session_transmission` 的留存原样生效。这是唯一不引入第二套计时的做法：现有的「一小时不会被数两次」是靠既有链路保证的，复制一份就会有两套。
  - 前提：`md:` 书行要有 `remote_uuid`（上传时 `linkToRemote` 写入）；`MdReadingState` 本来就按 `md:` url 记会话，所以不需要改记录侧。
  - 未验证：真机上两端时长的合并（需要两台设备 + 一个账号），属 M2-06 的验收范围。
- [x] **M2-06 · 放开同步与验收**（两仓）。确认服务端对 Markdown locator 原样往返，在 Android 精确 apply、seed 和重放路径通过后启用 Markdown 同步。执行主方案步骤 3、4、7、9，补测对端暂未下载书或尚未升级的情况。记录目标段落、当前点和最远点、会话汇总及各强停点结果。
  - 实现：`data/liseursync/MdSyncRunner.kt`（一个 sync pass：没游标就先取 `/v1/heads` 播种 → 逐页拉 `/v1/changes` → `410` 收游标并重新播种后**继续读**（不等下一轮）→ 重试暂存 → 补种有标记的 work → 推送有变化的位置）。折进 `LiseurSyncPositionSync.run()`（与 annotations 同形），`AppContainer` 注册。
  - **播种从 `snapshot_seq` 起步**：首次建立游标时用 heads 的序列做起点，历史不回扫；`since` 断言在测试里锁住。
  - **只认同 digest 的书**：`bindings()` 要求 `book_fingerprint` 里有 sha256，否则跳过。原因不是洁癖 —— 没有 digest 的书是服务器按标题命名的，而服务器刻意不给 bundle 签发 `ta:` 别名，那样命中的是**另一本同名书**的 work，同步过去就把一个人的位置写进另一个人的书里。同一份 digest 也用作出站 op 的 `edition_sha`。
  - **推送去重**：新增 `md_sync_pushed`（v5→v6 迁移），记已接受的 revision；`SyncOps.opIdFor(device, work, revision)` 保证同一 revision 重发是 `duplicate`，这张表保证平时根本不发。
  - 验证：`MdSyncRunnerTest` 8 例（真 MockWebServer：首次从 heads 起步再读一页并落在正确章节、410 后重建而非回放、没有绑定书的书架一个请求都不发、同 revision 不重发、新 revision 推送并记账、新绑定从自己的 head 补种且标记只消一次、只补一次不重复问、本轮到达的位置不回推）；`MdPositionReceiverTest` 20 例（新增移除书时清推送记录）；`MdDatabaseMigrationTest` 升到 v6 并断言四张表为空。
  - 审核修正（三条都会在真机上出问题）：① **暂存表会被别的 work 灌满** —— 事件流是整个账号的，原来每一页都把账户里每本书的最新 op 存进 `md_sync_staging`，几轮就把条目上限顶满、把真正属于 Markdown 的载荷挤掉；现在「没有本地书 **且** 载荷里没有 md locator」的 op 直接跳过（自己书上的 unreadable locator 仍然保留，那是等新版本）；② 推送遇到 4xx 原来 `return`，把后面所有书都跳过了，改成 `continue`；③ 补种时 `apply` 失败仍然消掉 seed 标记，等于把那本书的恢复线索丢了，改成全部落地才消。
  - 第二轮审核补充：**出站 status 已有通道** —— 过滤放开后 `owedStatus`（`LiseurSyncPositionSync` 里按书遍历）会为 Markdown 书构建状态 op，走的是既有的「先落盘再重发」规则，不需要另写；上一版说「没接」是错的。前提是 md 书的本地状态变更也记了 peer 的状态修订，这一点要真机验。
  - 第二轮审核修掉三处：① **回声** —— 同一轮里刚从账号拉下来的位置会被 `push` 当成自己的再发一次（新 op id + 别人的时钟），服务端会收下并当作新闻回给对方；现在本轮回调里记下「到达的书」，推送跳过它们；② **新绑定补种**原来根本没发生（没人写 seed 标记），现在 `markNewBindings` 在 pull 之后为「已绑定但没有推送记录」的书登记种子并拉 `/v1/works/{id}/positions`，且 heads 覆盖过的书不重复问；③ **移除下载**时清 `md_sync_pushed`（`MdImporter.forgetBooks`），让重新下载从「新绑定」开始；顺带把 runner 的 `LiseurSyncHttp` 改成与主 pass 共用一份连接池。
  - **真机/真服务器联调（2026-12-15，模拟器 + 平板 + 本地服务端）**：把 `tmp/lsrv` 重编译后重启（原来那个二进制比 bundle 代码还旧，第一次上传被当成 EPUB 拒了 422，正好验证了「按扩展名分派」这条），然后：
    - 用**客户端真实导出**的 bundle 走 curl 上传 → `201`，文件按清单标题落成 `Harness Engineering.zip`；目录里 `media_type` = `application/vnd.liseur.gitbook+zip`，`title`/`author` 取自清单（不是文件名）。
    - 原字节下载 → `200`、`application/octet-stream`、**sha256 与上传一致**。
    - locator 往返：`POST /v1/ops` 带 md locator（含中文引文）→ `/v1/changes` 取回，字段（含 `quote`）逐字一致，`edition_sha`/`progression`/`seq`/`device_id` 正确。
    - 16 KiB 边界：16384 字节 → `200 applied`；16385 → `400 locator_too_large`，响应体带 `limit: 16384`。与客户端 `MAX_BYTES` 完全对齐。
    - `resolve`：按 sha256 命中 bundle 自己的 work（high）；**按标题/作者会新建另一个 work** —— 这就是「只认同 digest 的书」那条守卫的实证。
    - 模拟器上的 App 已配对（账号 `mddevice`，`127.0.0.1:8585` 走 `adb reverse`），设置页显示「阅读位置在设备间同步 / Last sync: 1 reading position received」。
  - 真机抓到三个 bug（本地单测发现不了的 API 形状问题，已修）：① `/v1/works/{id}/positions` 的 `status` 是**数组**，我用 `optJSONObject` 读，状态 op 会被静默丢弃；② 该接口的 `ops` 是**倒序**（新→旧），补种时要按 seq 升序应用；③ 补种路径不经过接收器的 `afterCommit`，所以补到的位置**不会投影到书架**；顺带发现从未打开过的书没有 `reading_progress` 行，状态 op 会被直接丢掉（现在会建行）。
  - 未验：**平板锁屏有 PIN，没能配对**；`/v1/folders/{id}/books` 上传的 UI 入口 —— 资料库里 `canUpload` 排除了 Markdown 书（`!book.isMarkdownBook()`），所以 App 里目前**没有上传 Markdown 书的入口**，M1-05 的上传链只有代码没有按钮。两端位置互相可见的最后一步仍要一台已解锁的平板。

## 真机联调发现的两个新问题（未修，下一步）

这两条都是 2026-12-15 用模拟器 + 平板 + 本地服务端跑出来的，单测和 curl 都发现不了。

- [x] **M1-07 · 目录同步把 bundle 当成 EPUB 行**（Android，`RemoteCatalogRepository`）。手动浏览那条路已经分流（`BrowseCatalogRepository.add` 把 bundle 交给 `MdBundleDownloadWorker`，不建目录行），但**自动的目录同步没有**：`LiseurSyncCatalogClient` 已经解析了 `media_type`，`RemoteCatalogRepository` 合并目录行时却不看它，于是 bundle 变成一条普通 `books` 行，下载后交给 Readium 打开。真机现象：资料库里出现「Harness Engineering / Ada Lovelace」（进度条、作者都对），点开是 Readium 的 **“Couldn't open this book — An error occurred while trying to read asset.”**
  - 修法：目录 pass 的逐书循环里 `if (remote.isMarkdownBundle) return@forEach`。**是跳过不是等待** —— bundle 的入口是浏览页（那里已经排队 `MdBundleDownloadWorker`），镜像成目录行只会多出一张打不开的卡。
  - 验证：`RemoteCatalogRepositoryTest` 新增一例（目录里一本 EPUB + 一本 bundle，刷新后只有 1 行且是 EPUB），并**已确认去掉守卫该用例会红**（76 例里 1 failed），不是空转测试。
  - 影响面：之前真机上的「下载」走错了路；已下载的那条错行需要用户自己删掉，新的同步不会再产生。
- [x] **M2-07 · 平板上的出站同步空转**（Android，`MdSyncRunner` 等）。**根因不是 `server()` 或 token，是 `MdSyncRunner.bindings()` 读错了列**：它拿 `book.remoteUuid` 当 work id，而 `md:` 行根本没有 `remoteUuid`（有也为空），于是 `bindings` 永远为空 → `sync()` 第一行就 `return false` → 零请求、毫秒级返回。之前的「0.9 秒 SUCCESS、无日志」正是这个，不是网络/Keystore。
  - 修法：改用 `work_alias`（`identityDao.aliasesFor(peerId)`）取 work id，且只认同 `alias.usable`（high 或已确认）的名字 —— 低置信的猜测不能拿来同步。`remoteUuid` 只是目录自己的 book id，不是 work id（服务端 `user_book_works` 证实：book id 32 位、work id 64 位 sha256）。
  - 顺带发现的两个**同链 bug**（装了诊断包后真机跑出来的）：
    1. `BookFingerprintStore.of()` 先看 `book.openableUri()`，md 书没文件 → 返回 null → 摘要表里记得的 sha256 从来没被读 → resolve 退回标题/作者 → **低置信绑到同名重复 work**。改成 md 书直接读缓存摘要（不读文件）。
    2. `WorkIdentifiers.of()` 无条件带上 `partial-md5`，而 bundle 的 `partialMd5` 是空串 → 服务端 `normalizeIdentifiers` 判 `value==""` → **整个 resolve 返 400 `invalid identifier`**。改成只发非空值。
    3. `WorkResolver.strengthenable` 对 md 书（无 `openableFile` 但有摘要）也要算「值得重解析」；`MdBundleDownloadWorker.rememberDigest` 的 `fileModifiedAt` 从 `0` 改成 `null`（与 md 行一致，缓存校验才匹配）。
  - 修完真机实测（平板重装 debug 包 + 清数据后重新配对）：
    - 加书后首轮：`work_alias md:9f9f… → work 47db62a9… confidence=high edition_sha=1fbfbd8f…`（正确 work，不再错绑 `fc70d594…`）。
    - md 同步运行 798ms（修前 43ms 空转）：`md_sync_cursor` 建立（seq=3）、暂存 1 条。
    - 另一设备（模拟器令牌）发位置进 `md_sync_event` → 同步后写进 `md_progress`（`c_36f09bdf45ca / b:1:0.3`）、书架 `reading_progress.total_progression=0.15`（(0+0.3)/2 与公式一致）、游标到 6。
    - 平板在阅读器里翻到第 2 章、退出、同步 → 服务端收到新 op（seq 7，`device_id=5ca7ddfdea`、`work_id=47db62a9`、`edition_sha=1fbfbd8f…`、`path="Chapter 1.md"`、`anchor=b:0:0.000000`、`progression=0.5`）——**出站链也通了**。
  - 审核抓到一个**回声并导致书架不投影**的 bug：`MdPositionReceiver.receive()` 开头 `drainLocked(dao, account)` 没把外层 `moved` 传进去（用了默认空集）→ 排空阶段应用的书不在 `moved` → `afterCommit` 不调用（书架不更新）且 runner 的 `arrived` 集合为空 → `push` 把刚收到的远端位置用本机 deviceKey 重新发了一遍（新 op、别人的时钟）。修：`drainLocked(dao, account, moved)`；`retryStaged` 的按 work head 补种路径也加进 `arrived`。两条测试锁住（去掉修复 2 failed）。
  - **设计风险（未改，记下）**：per-work 顺序规则下，一条永远放不下的 op（例如另一设备用不同版本章节路径推的位置）会把该 work **永久卡住**（后续 op 只入库不应用，直到 30 天暂存过期）。本次实测就遇到了（curl 造的 `a.md` 垃圾 op 卡住了整个 work）。后续可考虑：同 work 连续 N 次失败后标记不再阻塞、或过期时间更短。
  - **M1-07 的副作用（已修，见 M1-08）**：bundle 不再建目录行 → 设置页「下载全部图书」只数目录行，bundle 从「下载全部」里消失。
- [x] **M1-08 · 让「下载全部」看见 bundle**（Android，`BulkDownload`、`RemoteCatalogRepository`、`BookDownloadRepository`、`MdBundleDownloadWorker`、`ServerAccountViewModel`）。bundle 在下载前没有书架行，批量下载读的是 `books` 表所以看不见它。
  - 实现：`RemoteCatalogRepository.unownedBundles()` 从目录列出「本机没有的 bundle」（按摘要/已绑定的目录 id 排除），`bulkEstimate` 把它按字节计入估价、`enqueueAll` 用 `MdBundleDownloadWorker.enqueue(..., batchId)` 排队，并给请求打上同一个 `batch:<id>` tag —— 进度、总数、取消都沿用现有批量机制（清理 worker 按 tag 取消，计数按 tag 数 WorkInfo）。
  - `BulkDownloadEstimate` 新增 `bundles`（排在 books 之后），`limitedTo` 按同一处切两列表；`downloadAll(limit)` 同步切分。
  - 真机验证（平板，`192.168.3.214:8585`）：对话框从「1 本书」变成「下载 2 本书？约 11 MB」（剩下两个 bundle；已下载的 Harness Engineering 被摘要排除）；确认后进度显示「正在下载图书：1 / 2」→「已下载 2 / 2 本图书」，`md_book` 增到 3 本、书架 4 行；再点一次显示「所有图书都已在本设备上」。
  - 测试：`RemoteCatalogRepositoryTest` 3 例（bundle 被列出、已下载的按摘要排除、上传的按目录 id 排除）；`BulkDownloadTest` 1 例（`limitedTo` 在 books/bundles 同一处切）。
  - 已知边界：bundle 下载不参与批量下载的「剩余空间」守卫（`BookDownloadWorker` 的 `KEY_GUARD_SPACE`），空间不够时由导入失败兜底；批量中止（取消/账号切换）会通过 tag 一起取消。

## 服务端审核发现的问题（2026-12-15，已修）

- [x] **M1-09 · bundle 被改成 `.epub` 后整条链失效**（服务端，`internal/gitbook/sniff.go`、`internal/content/`、`internal/api/uploadbundle.go`）。扫描只看扩展名分派：`book.epub` 交给 EPUB 校验器 → 失败 → 命中「按文件名编目」容错 → 变成 `application/epub+zip` + `BookActive` → 书架出现 Read 按钮 → 点击 415；同一份字节上传则被 422 拒收，客户端连重发都做不到。这正是 commit message 里「format 而非文件名判定」没做到的地方。
  - 修法：先 EPUB 后 bundle（EPUB 本身是 ZIP，反过来会让每个正常 EPUB 白跑一遍全量解压）。`readBook` 返回第二个值「EPUB 解析是否成功」，失败时 `bundleAfterEPUBRefusal` 先读四字节闻 ZIP 魔数，是 ZIP 再 `gitbook.Validate`；通过就按 bundle 编目，并把 `OriginalFilename` 改成 `.zip`（`RelativePath` 不动，那是文件真实位置）。上传入口走同一条二次判断。
  - 指纹跟着字节走：`fingerprintIfMissingFor` 对没有指纹的书先闻魔数，bundle 即使叫 `.epub` 也不会被签 `partial-md5`（两个 ZIP 前缀可能同名两本不同的书）。
  - 验证：content 三例（`.epub` 名的 bundle 观察成 bundle、真坏 EPUB 仍按文件名编目、普通 ZIP 不改判定）、api 两例（`.epub` 名的 bundle 上传 201 且落盘 `.zip`、垃圾文件仍 422）。
- [x] **M1-10 · 上传与扫描用两套 limits**（服务端，`content.Reconciler.BundleLimits`、`content.Ingester.BundleLimits`、`api.BookIngest`）。`inspectUpload` 用 `gitbook.DefaultLimits()`，pass 用 `r.bundleLimits()`，而 `NewReconciler` 从不设置 `r.bundles`，两处一旦配置不同就会「上传收下、扫描拒收」。现在走同一条：路由问 ingester，ingester 问 reconciler。测试断言两者相等。
- [x] **M1-11 · `.ZIP` 落盘成 `Book.ZIP.zip`**（服务端，`content.bookStem`）。`isBundleName` 用 EqualFold 收大写扩展名，剥扩展名却是大小写敏感的 `TrimSuffix`。改成按 `path.Ext` + EqualFold 剥。测试补 `Harness Engineering.ZIP` → `Harness Engineering`。

## M3 · 高亮、笔记和书签

先确定持久化标注身份与删书生命周期，再接三类动作。此阶段复用 M2 接收机制和现有标注 API。

- [ ] **M3-01 · Room 迁移和保留策略**（Android，`MdDatabase`、`MdAnnotationRepository`）。保存 wire ID、章节路径、服务端 rev/seq、待发请求与墓碑；把移除书籍内容和用户删除标注拆开。完成标准：旧库升级后原笔记和书签可看，同 SHA 重下可重新挂载，历史只有文本哈希的标注留待确认定位。
- [ ] **M3-02 · 三类动作与协议映射**（Android，`MdAnnotationRepository`、`LiseurSyncAnnotations`）。段落笔记走带正文的 `highlight`，同一条笔记清空正文后保留原 ID，书签走 `bookmark`。处理版本、调色板、UTF-8 摘录长度和服务端限制。完成标准：移动端列表、选区、颜色和正文双向一致，现有 EPUB 标注保持原语义。
- [ ] **M3-03 · 出站、对账和冲突**（Android，`LiseurSyncAnnotations`）。先持久化发出的字节，再按已发送版本处理 ACK 与冲突；删除使用带 rev 的现有接口。完成标准：发送后又编辑、两台设备各自离线修改、离线删除撞上线上修改、ACK 丢失，均按协议落到可追踪结果，未发送编辑仍保留。
- [ ] **M3-04 · 首次下载与切换账号**（Android）。使用可按 work 过滤的标注流，独立记录 `high_water` 和 `next_since`。先取起点再对账现存集合，按版本、序号和墓碑补拉并发变化。新绑定与超过墓碑保留期的设备先对账，再继续增量。完成标准：B 晚于 A 的标注创建才首次安装，仍能得到当前有效标注；已删除标注不会随旧本地副本或快照复活；切换账号后不交换同步记录。
- [ ] **M3-05 · 手机端交付验收**（两仓）。从空的 B 安装重新跑主方案 1–9 步，记录两个真实技术书样本及最小样本的结果。发行验证包含 FOSS、Play 和启用 R8 的构建；服务端覆盖 SQLite 与 PostgreSQL 的编目和绑定。全部通过后将手机端首版标记为已验收。

## W1 · Web 只读

- [ ] **W1-01 · 独立只读路由和授权**（服务端）。从书架进入 Markdown 阅读，接入目录、章节前后跳转和资源路由。每条路由验证文件夹授权，资源从清单查询。完成标准：授权撤销后，已知 URL 也不能读正文和附件。
- [ ] **W1-02 · 渲染与隔离**（服务端）。复用现有阅读器安全边界，约束正文、SVG、链接和脚本来源，使用本地 Mermaid 和 KaTeX。完成标准：两本实际技术书可以正常阅读，不可信内容无法访问登录上下文、运行自带脚本或发起未经授权的请求。浏览器 DOM 可与手机不同，Web 只读页不参与同步定位。
- [ ] **W1-03 · 浏览器验收**（服务端）。用真实浏览器跑书架、目录、跨章链接、图表、资源授权撤销和 EPUB 回归，附验证记录。

## 待单独立项

- [ ] 已绑定作品的新版本关联，以及位置、标注的跨版本重新锚定。
- [ ] Markdown 全书笔记及导出是否同步。
- [ ] 服务端全文索引、Calibre 目录支持，以及其他阅读客户端的互操作。

## 验收记录格式

每次验收登记一条记录，可直接附在对应 PR 或 Issue，并在看板放链接。

| 字段 | 内容 |
| --- | --- |
| 任务与日期 | 任务编号、验证日期、结论 |
| 环境 | 服务端版本及数据库，A/B 的 Android 构建和设备类型 |
| 输入 | 样本书与 bundle SHA，涉及的验收步骤 |
| 结果 | 可复现步骤、实际结果、日志或截图位置 |
| 余项 | 未覆盖情况、失败项对应任务、下次复测条件 |
