# 2026-12-14 D6 Activity Center & XCA Pulse 实施与安全收尾记录

Status: feature-frozen (D6-Final)

## D6 与 D6-Fix 收尾摘要

1. **P1-01 统一活动访问与参与资格**：新增共享纯策略层 `backend/internal/activity/domain/policy.go`，修复 `ResolveScanContext()` 仅在草稿时拦截未授权访问及 `CheckIn()` 漏检活动可见性的问题，统一报名、扫码上下文、Passkey 证明申请与签到提交的资格规则；管理权限不替代参与资格；保留本人既有合法历史 Activity Pass 与 Passport。
2. **P1-02 统一 Pulse 挑战验证与限流**：将 `ResolveScanContext`、`CheckStepUpIntent(activity_checkin)` 与 `CheckIn` 纳入统一账户/目标/来源限流与 PostgreSQL `auth_rate_limits` 持久失败预算，阻断跨接口/省略节点绕过及匿名手动口令探测；内存限流器具备 `8192` 硬上限确定性驱逐；修复 `grace_seconds > rotation_seconds` 回溯窗口并使用常量时间比对；Passkey 证明在最终 `CheckIn` 单事务内按实际消费的 `challenge_id` 绑定消费。
3. **P2-01 受限事务授权句柄**：重构 `backend/internal/authorization/activity_tx.go` 与 `activity_handles.go`，将 SQL 收敛至私有包 `backend/internal/authorization/internal/activitysql/`，`backend/internal/activity` 零 `pgx`/`pgxpool` 依赖；句柄具备回调结束失效、粘性错误回滚、跨活动与未声明目标拦截，以及固定锁顺序提交前复核。
4. **P2-02 报名容量与候补一致性**：禁止缩容至低于有效报名人数；扩容、取消与管理员释放名额时按稳定候补序重新核验账户、成员与可见性并递补；新报名不得越过既有合法候补；管理员调整受容量、资格与候补策略约束。
5. **P2-03 / P2-04 投影生命周期与签到统计**：在不更新数据库版本号（保持 v10）的前提下为 `activity_projection_tokens` 增加 `expires_at`、`revoke_source`、不可变触发器与生命周期/签发者失权/可见性收窄自动撤销；修正 `LoadPulseStats` 区分有界资格队列与开放节点、待签到与最终缺席，无确定分母时 `eligible_count`/`attendance_rate` 为 `null`。
6. **工程质量与二维码可靠性**：在 `app/features/activity/activity.test.ts` 引入独立成熟解码器 `jsqr`（仅 `devDependencies`）执行版本 1–10 往返解码验证，期间发现并修复了 `qr.ts` 的两处高版本真实缺陷（BCH 格式/版本位余数运算错误及版本 7–10 对齐图形被时序线遮蔽跳过），同时消除 `markdown.ts` 与 `qr.ts` 全部 4 处认知复杂度警告，并补齐前端跨账户订阅、请求取消与卸载清理。

## D6-Closeout 最终安全收尾

1. **Closeout-01 高风险受限句柄强制二次认证**：移除 `ActivityWriteSpec.StepUp`，将 `CancelActivity`、`ArchiveActivity`、`AddOrganizer`、`RevokeOrganizer`、`ManualCheckIn`、`RevokeAttendance` 的目标绑定证明校验收敛至 `ActivityAdminWriteTx` 句柄内部（通过 `activityLease.confirmBound` 直接依据实际参数计算绑定摘要并一次性原子消费证明与归因审计），同时在 `activityLease.runAdmin` 内强制 `globalOnly` 边界。新增绕过 `activity.Service` 直调受限句柄的负向集成测试（`TestActivityHighRiskHandlesRequireBoundStepUp`）。
2. **Closeout-02 候补递补并发语义**：明确 `PromoteEligibleWaitlisted` 的 `READ COMMITTED` 线性化点（仅锁定 `activity_registrations` 而不反向锁 `users`，确保与成员暂停/账户停用无死锁），并在 `AdjustRegistration` 补齐候补 FIFO 顺序校验，禁止新报名或管理员直接将后排/新用户插队至合格候补之前。新增真实 PostgreSQL 确定性锁屏障双向竞争测试（`TestCloseoutWaitlistBidirectionalConcurrencyRaces`）：候补递补与成员暂停、候补递补与账户停用、扩容递补与资格撤销、候补资格恢复与新报名及管理员调整竞争。
3. **Closeout-03 v10 迁移治理与兼容性**：
   - **已核实的本地开发库状态**：本地 `xca_dev` 已完成硬化 v10 对齐，核实结果为 `version = 10`、`dirty = false`、`activity_projection_tokens.expires_at` 与 `revoke_source` 均已存在、全部 8 个关键活动触发器均已启用，且原有账户、成员与角色记录数量未变。
   - **迁移方案与远程环境要求**：保留单一 `000010_activities`（从未在 `b0341e7` 之后提交或发布至远端）。强化 `activityStructureFingerprint` 显式核验 `expires_at`（`timestamptz NOT NULL`）与 `revoke_source`（`text`），并在后端启动期通过 `migrations.CheckActivitySchema` 拒绝旧版或不兼容 v10；更新 `000010_activities.down.sql` 对 4 个 D6-Fix 触发器/函数使用 `IF EXISTS`，并在 `schemaGuard` 仅对显式 `migrations.Down` 精确匹配硬化前本地旧版 v10 指纹，不放宽 `Up` 或任何损坏结构校验。隔离库完整回归 `TestOldV10RejectionControlledRecoveryAndRuntimeAuditRole` 验证了全新初始化、运行角色对 `activity_audit_events` 只读 `SELECT`、旧版 v10 被 `Up` 与启动期双重拒绝以及 `Down → v9 → Up → 硬化 v10` 完整保留 D1–D5 数据。远程测试 / Staging / Production 数据库在上线前仍须由运维独立确认其当前版本为 v9（预期未应用过未提交的 v10 草案）后再执行 `migrate up`。

## D6-Final 最终授权修复与功能封板

1. **消除通用状态转换二次认证绕行**：从受限句柄 `ActivityAdminWriteTx` 移除通用 `TransitionActivity()`，替换为明确的 `PublishActivity()`（仅 `draft → published`）与 `CompleteActivity()`（仅 `published → completed` 并关闭活跃签到会话），底层 `transitionStandardStatus` 仅允许这两条常规路径，确保 `cancelled` 与 `archived` 只能通过强制二次认证的 `CancelActivity` / `ArchiveActivity`（且后者强制 `globalOnly`）执行。
2. **人工补签 `is_late` 显式绑定**：`StepUpIntent.IsLate` 与人工补签 HTTP 请求均使用 `*bool`（OpenAPI `ManualAttendanceRequest` 将 `is_late` 标为必填，`ActivityStepUpTarget` 同步新增 `is_late`），`BindAttendanceOverride("manual", ...)` 强制要求非空 `isLate` 并将其纳入绑定摘要（禁止缺失时隐式降级为 `false`），`"revoke"` 要求 `isLate == nil` 并保留既有撤销绑定语义；前端 `PulseAttendancePanel.vue` 在发起补签二次认证时显式传递 `is_late`，后端受限句柄与 HTTP 集成测试已覆盖缺失拒绝、`false ↔ true` 篡改拦截、合法签发与单次消费。
3. **旧版 v10 受控恢复参考流程**（仅适用于尚未对齐且无 D6 数据的历史本地副本）：停止连接该库的 Go API → `pg_dump -Fc` 逻辑备份 → 只读确认全部 D6 业务表及 `activity_admin` 角色/审计计数为 `0` → `go run ./cmd/migrate down --confirm`（核验 `version = 9, dirty = false` 且 D1–D5 数据完好）→ `go run ./cmd/migrate up`（核验 `version = 10, dirty = false`、`expires_at`/`revoke_source` 与 8 个触发器启用）→ 重启 API 核验 `/readyz`；禁止直接改写 `schema_migrations` 或删除数据卷。

**封板结论**：D6 已完成功能封板（Feature Frozen），后续仅处理实际缺陷。

## 人工验收清单（未在自动化中覆盖的物理环境项）

- [ ] 使用真实 iOS / Android 手机系统相机扫描投影大屏上的动态二维码（含高熵 `#pulse=` 片段及 30 秒轮换边界）。
- [ ] 在真实物理投影仪 / 强环境光教室屏幕核验全屏投影对比度、静区留白与环形倒计时视觉表现。
- [ ] 在目标 HTTPS 域名（Staging / Production）使用真实物理安全密钥或平台生物识别 Passkey 复核增强签到与高风险二次认证。
- [ ] 在目标生产反向代理（Nginx / EdgeOne Makers）下复核 CSV 导出下载与 `X-XCA-Pulse-Display` 转发。
