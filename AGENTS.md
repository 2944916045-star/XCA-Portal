# XCA Portal — Agent 工作规范

XCA Portal 是 [XAUFE-CA](https://github.com/XAUFE-CA) 官方门户。改代码前先读以下文档：

- [工程质量规则](docs/architecture/engineering-quality.md)：门禁、规模阈值与分级。
- [测试注册表](docs/testing/README.md)：测试层级、执行计划与注册表核对。
- [Go 后端](docs/architecture/backend.md)：配置、健康检查、接口定义与本地依赖。
- [账户与成员](docs/architecture/accounts.md)、[角色组与邀请审批决策](docs/adr/0005-global-admin.md)、[正式环境操作手册](deploy/RUNBOOK-D4.2.md)：全局管理员初始化、恢复、升级与邀请授权。
- [OIDC 接入](docs/architecture/oidc.md)、[密钥与退出运维](docs/architecture/oidc-operations.md)：固定同源 Issuer、协议边界和独立客户端验收。
- [全局角色与权限](docs/architecture/authorization.md)、[管理后台与操作审计](docs/architecture/admin.md)、[活动中心与 XCA Pulse](docs/architecture/activities.md)：事务授权、管理范围、活动与动态签到。
- [终端扩展接口](docs/architecture/terminal-extending.md)：修改 `app/features/terminal/` 前必读。
- [首页入场](docs/architecture/home-intro.md)、[入场场景](docs/architecture/intro-scene.md) 与 [站点框架](docs/architecture/site-shell/README.md)：首页动画、场景绘制与站点框架。
- [docs/AGENTS.md](docs/AGENTS.md)：文档写法。

除标注 SHOULD（需审查说明的建议）或 MAY（可选方案）的条目外，其余条文均为强制要求。

## 仓库布局

采用 Nuxt 4 应用目录（srcDir 为 `app/`）：页面只做组合，交互特性自成模块，正文与资产外置，门禁与检查独立于应用代码。

```text
app/                    门户应用（Nuxt 4 srcDir）
  assets/               门户 CSS 与自托管字体子集
  components/           跨页面展示组件，按场景分子目录
  composables/          跨组件状态与能力
  config/               站点标识、路由与导航配置
  data/                 结构化数据与终端虚拟文件
  features/             自包含交互特性，一个特性一个目录
    activity/           活动中心、报名候补、XCA Pulse 动态签到与个人活动档案
    admin/              按账户隔离的后台查询、成员和邀请变更、角色委派与审计展示
    auth/               应用级会话与 Passkey 流程
    authorization/      当前账号权限读取、状态与展示控制
    context-menu/       上下文菜单
    intro/              首页入场
    oidc/               身份提供方的授权与退出交互
    tagline-flame/      页脚标语火焰
    terminal/           浏览器终端
  i18n/                 翻译入口与双语资源
  layouts/              门户布局
  pages/                路由，只做组合
    activities/         公开活动中心、详情、XCA Pulse 签到、控制台与全屏投影路由
    account/admin/      个人中心内的 /admin 路由，共用侧栏、窄屏抽屉与移动端 Dock
  plugins/              客户端插件
  utils/                共享工具函数
server/                 Nitro 服务端路由：`/api/v1/`、两个标准发现地址的代理与构建期正文只读接口
  api/v1/               /api/v1/ 到 Go 上游的代理
  api/documents/        构建期解析的正文只读接口
  middleware/           个人中心与管理路由的缓存、来源和索引策略
backend/                Go 认证后端、接口定义、镜像构建与独立检查入口
deploy/                 Go 后端生产与预览环境的 Docker Compose、配置模板与部署脚本
content/                可直接编辑的 Markdown 正文与页面元信息
docs/                   架构说明、测试策略、ADR、术语与写作规范
scripts/                门禁、测试计划与构建工具
tests/e2e/              Playwright 用例、图片基线与测试辅助
public/                 静态资产
  intro/                入场日夜天空全景纹理
.agents/                 Agent 资源与过程材料
  notes/                 未解决事项、计划与必要过程记录
  skills/                可复用的方法与模板
.github/                CI 工作流与 PR 模板
  actions/             CI 复用的门户依赖准备
  workflows/           门禁、候选构建与专项浏览器回归
```

根目录配置、依赖与命令以清单和配置文件为准。环境准备、端口与共享依赖见 [工程质量规则](docs/architecture/engineering-quality.md)。

扩展去向：新路由进 `app/pages/`，只做组合。新展示组件按场景进 `app/components/<场景>/`。新交互特性进 `app/features/<特性>/`，按职责分层。Nuxt 服务端路由进 `server/`：`/api/v1/` 与两个标准发现地址只转发到 Go，构建期正文只读返回。OIDC 不替代门户会话，不放开跨域 Cookie 或传递应用凭据。独立测试客户端只放在 `backend/tools/oidcclient/`，不随应用发布。Go API、认证能力与镜像构建进 `backend/`。生产与预览环境容器部署配置进 `deploy/`。新检查脚本进 `scripts/gates/` 并接入门禁。静态资产进 `public/`，结构化正文进 `content/`。Agent 过程材料进 `.agents/notes/`，可复用能力进 `.agents/skills/`。

子文件职责不在本文件展开，按修改范围读取目录级说明。改 `scripts/` 先读 [scripts/AGENTS.md](scripts/AGENTS.md)，改 `deploy/` 先读 [deploy/AGENTS.md](deploy/AGENTS.md)，改 `.agents/` 先读 [.agents/AGENTS.md](.agents/AGENTS.md)。测试相关改动读 [测试注册表](docs/testing/README.md)。入场、终端与站点框架改动读对应架构文档。

## 运行入口

运行、检查与构建命令以 `package.json` 为准，环境准备、共享 UI 依赖和完整检查说明见 [工程质量规则](docs/architecture/engineering-quality.md#共享-ui-依赖)。

启动前检查本项目的 dev 服务器与端口占用。检测到 dev 服务器已经开启时直接复用，不重复启动或另起实例。已有服务异常时先报告，未经用户授权不得接管或重启。不终止无关进程或自动换端口。保持 PowerShell 和 Linux/WSL 兼容，通用脚本不硬编码盘符、分隔符或 Unix 命令。

## 修改流程

1. 阅读本文件及任务相关源码、配置、文档。检查分支与 `git status --short`，保护未提交修改和未跟踪文件。
2. 定位真实调用链，区分门户消费层和共享 UI 问题，明确根因、范围、依赖和验证方式。
3. 最小化修改并复用现有实现。禁止重复状态源、无意义抽象、为了行数拆文件、补丁式 CSS、强制重渲染及无依据的新依赖。
4. 执行适用检查、审查 Diff、同步必要测试与文档。如实说明失败、跳过和未验证风险，不得未经验证宣称修复。
5. 不得用 suppress、`any`、跳过测试或扩大忽略掩盖缺陷。阈值例外与误报的审查流程见工程质量规则。
6. 不得自行清理工作区、重置、覆盖用户改动。未经明确要求，不执行 commit、push、rebase 或修改历史。

## 约定

- **组织对齐**：遵守 [XCA 项目开发与协作规范](https://github.com/XAUFE-CA/.github/blob/main/COLLABORATION.md)。规范包含 AI Agent 开发与 AI 辅助协作（第 1–2 点）、Git 提交与代码审查合并（第 3–5 点）、Issue/PR 协作与证据真实性（第 6 点）。

  贡献指南、行为准则、安全说明直接引用 [组织默认社区健康文件](https://github.com/XAUFE-CA/.github)，不在本仓库重复维护或改写。提交信息遵循 Conventional Commits，格式与类型以组织规范第 4 点为准，实质性 AI 参与按第 2 点在 PR 披露。本文件只维护门户项目级补充约束，与组织规范冲突时以其强制性要求为准。

- **标识与范围**：官方门户使用既有 XCA 标识，不发明学社全称，不引入学校官方 Logo 或未经授权资产。后台沿用账户会话、成员状态机和全局角色授权，不另设登录或部门角色。社区业务与外部单点登录不属于管理后台范围，文案不伪造已开放能力。
- **管理员授权**：角色组只展开为固定角色。管理角色要求账户和成员资格有效，角色管理还要求三项角色同时有效。不得单授角色管理员、隐式恢复权限或使最后一位全局管理员失效。仅通过受控 CLI 初始化或恢复全局管理员。使用授权事务中的受限句柄，逐角色审计，保留历史与关联标识。
- **邀请与审计**：Web 与 CLI 复用 `internal/invitation`。普通邀请不授予成员资格，成员和部门不推导角色。仅全局管理员可签发带角色的成员邀请。二次认证绑定完整目标，Web 授予全局管理员及创建或撤销相应邀请仅用 Passkey。激活复核原始角色分配、当前权限与全部预设。证明消费、业务写入和审计任一失败均回滚，敏感写入不自动重试。成员和邀请审计与权限审计分域读取。邀请凭据只显示一次，链接片段由首页终端接收，不进入查询参数、日志、审计或持久状态。
- **工具链**：前端使用 Nuxt 4、Vue 3、严格 TypeScript 和 Nuxt Content 3。后端使用独立 Go 模块，版本与检查入口见 [Go 后端](docs/architecture/backend.md)。使用 Bun 和现有锁文件，不混入其他包管理器。Neoverse-UI 使用 npm 精确版本，不检出或同步共享库工作区，不直接修补 node_modules、dist 或锁文件复制产物，共享 UI 升级策略见工程质量规则。不擅改 Nuxt 别名、SSR、PostCSS、端口和共享依赖版本。
- **分层职责**：页面负责组合，站点组件负责展示，composables/config 负责公共能力，首页轮播语句由独立数据文件维护。终端 Core 保持纯逻辑，不依赖 Vue、DOM、展示层或命令集合。

  命令通过上下文能力访问服务，不直接操作 DOM、路由或操作系统 Shell。`client-session.ts` 是命令和 Session 的组装入口，components 负责终端适配，执行与展示生命周期分离。

  首页入场的展示编排位于 `app/features/intro/`，由该模块的 presentation 负责 Boot/Dock/Reveal，终端只保留展开、系统识别与字宽测量。入场模块可以依赖终端，终端不得反向依赖入场，两侧共用的能力下沉到 `app/utils/`。

  `server/` 只把 `/api/v1/` 转发到 `NUXT_BACKEND_API`，并只读返回构建期解析的 Markdown 正文；不承载业务逻辑、认证判断或会话状态。接口行为以 OpenAPI 与 Go 服务为准。

- **共享 UI**：优先级为现有 Neoverse-UI 组件 → 公开 token/API → XCA 页面布局与标识表达。不复制共享 CSS、依赖私有 class/DOM/变量，不在门户建立第二套基础 UI、token、材质或光标系统。导航、分段控件、输入框及滚动条使用共享默认尺寸和材质，不在消费端放大。颜色、文字、间距、圆角、边框、阴影和动画沿用现有 token，页面几何、图片比例、ASCII 字形可用有依据的局部常量。共享 UI 材质的边缘与模糊由共享运行时负责，先查接入、层级、生命周期和公开 API。通用缺口登记到共享库 `contracts/component-requests/`，不擅改兄弟仓库。
- **终端安全与会话**：浏览器白名单解释器，不执行用户系统命令、子进程、eval、动态脚本或读取主机文件，虚拟路径限制在虚拟工作区。单一 Host / Session，入场、展开、重播不得创建多个同步实例。刷新、路由返回、跳过、resize 都有确定终态，不重放副作用。认证结果以 Go 服务端为准，前端状态不是授权。敏感回答不进历史、草稿、输出或日志。
- **终端交互**：点击终端后完成当前打字输出单元再暂停并隐藏光标，点击终端外部恢复，不能仅 mouseleave 恢复。使用共享 UiTerminalPrompt、Surface、Transcript、Line，输入支持 IME、历史、Tab、取消、焦点与键盘路径。取消或超时后不得追加旧输出、执行旧副作用。卸载清理异步任务、订阅、监听和动画。输出可选择复制，阅读历史不抢滚，输入和提交恢复合理跟随，滚动行为沿用共享接口。首页逐行启动日志和字符画使用等宽度量适配，不堆空格、固定像素或产生意外滚动条，首页动画只在首页运行。
- **字体**：Maple Mono NF CN 自托管 WOFF2 子集及真实 Italic 不得换为整包字体或恢复字体选择器。字体生成与许可证见 [字体与资产维护](docs/architecture/fonts.md)，新增可渲染中文后更新子集和覆盖清单。
- **客户端与无障碍**：根节点 data-theme 支持 light/dark/system。切换主题和语言不重建 Session，不丢目录、历史、草稿和外观。浏览器 API 控制运行环境并有降级，协调 SSR/Hydration，共享 Glass Runtime 保持唯一并正确刷新/销毁。尊重 reduced-motion，跳过动画仍可读、可操作，不留遮罩，背景低对比，不抢内容层级。保持可见焦点、控件标签、文字对比和移动操作区。
- **双语与内容**：中文默认，英文完整支持。界面用 `useSiteLocale().t()`，命令用 `ctx.t()`，两份 locale key/插值一致。页面正文与对应元信息维护在 `content/` 的双语 Markdown，不在 Vue 或 locale 重复存放，翻译与资源位置见 [docs/terminology/translation.md](docs/terminology/translation.md)。Hero 轮播语句不在组件重复维护。动态输出以文本渲染，验证导航和资源目标。
- **敏感数据与资产**：不提交凭据、Cookie、私人数据或环境文件。资产来源、授权及再分发条件明确。

## 事实依据

| 事项 | 来源 |
| --- | --- |
| 命令、端口、依赖 | `package.json`、`nuxt.config.ts`、[工程质量规则](docs/architecture/engineering-quality.md) |
| 标识与导航 | `app/config/site.ts`、`public/brand/`、布局及双语资源 |
| 终端当前接口 | [终端扩展接口](docs/architecture/terminal-extending.md)、`app/features/terminal/` |
| 首页入场、入场场景与站点框架 | [首页入场](docs/architecture/home-intro.md)、[入场场景](docs/architecture/intro-scene.md)、[站点框架](docs/architecture/site-shell/README.md) 及各文档列出的源码 |
| Go 后端与认证接口定义 | [Go 后端](docs/architecture/backend.md)、`backend/` |
| 角色组与邀请授权 | [决策](docs/adr/0005-global-admin.md)、[管理后台](docs/architecture/admin.md)、[正式环境操作手册](deploy/RUNBOOK-D4.2.md) |
| 质量规则与决策 | [工程质量规则](docs/architecture/engineering-quality.md)、`scripts/gates/quality-budgets.json` |
| 测试层级与执行计划 | [测试注册表](docs/testing/README.md)、`scripts/tests/test-registry.ts` |
| 验证 | `scripts/gates/check-*.ts`、`app/**/*.test.ts`、`tests/e2e/` |

源码、配置和最新用户决策优先于过期文档，查实矛盾后修正文档，不按旧描述改写正常代码。

## 格式、规模阈值与验证

- 遵守 EditorConfig、Git attributes、Biome、Prettier。UTF-8/LF、两空格、双引号、分号、末尾换行。
- 源码注释使用双语，英文在上、中文在下，每条一句话，不复述代码，不写 `名称：含义；含义` 式说明。注释随代码同步更新。
- Biome 负责代码、CSS、JSON、SVG 的格式与 import assist，Prettier 只管 Markdown/YAML。按修改范围格式化，不冲掉用户其他工作。
- `lint` 与 `format:check` 独立，不得把格式通过说成 Lint 通过。Lint 无 error、硬上限与例外、软阈值审查和重构的分级执行以 [工程质量规则](docs/architecture/engineering-quality.md) 为唯一规范。

| 改动 | 验证 |
| --- | --- |
| Markdown/YAML/翻译 | 格式、文档阈值、链接检查、双语一致与内容加载 |
| TS/架构/检查脚本 | 类型、单测、架构及阈值检查 |
| CI/命令入口 | check:references、对应工作流运行 |
| 终端命令/UI/样式 | check:terminal、核心单测、相关 E2E |
| 新增/移动测试 | check:tests 注册表核对、对应层级测试 |
| 主题/极光玻璃/滚动/动画 | 浅/深/system、尺寸变化、减少动画、跳过/恢复、焦点与滚动回归 |
| 依赖/构建配置 | 类型、生产构建、开发/预览启动，确认共享 UI 依赖均来自 registry |

重要改动执行 `bun run check` 与 `bun run test:e2e`，或明确报告阻塞和未覆盖范围。桌面/窄屏、中英、鼠标/键盘 SHOULD 覆盖。截图问题依据实际渲染核实，自动化结果不等同用户最终视觉验收。

## 文档与交付

- 根 AGENTS 只放全局约束和入口，模块例外确有需要才下沉，不创建空模板或重复规范。
- 每个 AGENTS.md 都包含所在目录的结构介绍：注释目录树、根文件职责与扩展去向，便于 AI 定位。新增或移动文件时同步更新对应树。
- 修改本文件时保持条目自包含，细节链接到专题文档。内容增长先压缩或迁移，仍超出阈值才按工程质量规则登记带原因的精确上限。
- 公共接口和架构决策同步专题文档，历史文档标明状态。文档修改者负责核对事实与入口，审查者审核阈值例外和职责。
- `docs/AGENTS.md` 的空格标点与行文规则、[docs/terminology/](docs/terminology/README.md) 的术语、用词与翻译规则适用于全仓库 Markdown 与产品文案，含根 AGENTS、README 与过程材料。其结构规则仅约束 `docs/` 子树，术语与缩写的全称只在对照表维护。
- `docs/` 只放当前架构、现行接口、采用的 ADR 及写作规范。审计快照与实施计划归 `.agents/notes/`，命名、更新与归档规则见工程质量规则。`.agents/skills/` 放可复用的方法与模板，其余子目录预留给 commands 等 Agent 资源，不放过程材料。
- 完成前核对 Diff/status，交付修改原因、文件、实际验证结果、失败和遗留风险。
- 只有明确请求才提交；提交信息按 [组织协作规范](https://github.com/XAUFE-CA/.github/blob/main/COLLABORATION.md#4-git-commit-message-规范) 使用 Conventional Commits，提交前直接调用 `conventional-commits` skill（`.agents/skills/conventional-commits/SKILL.md`）。多 Agent 如被授权，先按模块协调文件所有权，不相互覆盖。

相关测试与实现同笔提交，不另拆测试提交。远端 CI 与 required checks 的配置和结果须分别核验。
