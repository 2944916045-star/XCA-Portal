# 文档写作规范（AI）

适用范围：空格与标点、用词与语气两节及 [术语体系](terminology/README.md) 适用于全仓库 Markdown 与产品双语文案，含根 `AGENTS.md`、README 与 `.agents/` 过程材料。其余各节约束 `docs/**/*.md`。根 `AGENTS.md` 的强制约束继续有效，冲突时以根规则为准。本文件约束写法，不改变文档事实依据和职责划分。

## 目录结构

```text
docs/
  AGENTS.md                     本文件：全仓库行文规则与 docs 结构规范
  testing/                      测试层级、执行计划与浏览器回归（入口 testing/README.md）
    README.md                   测试层级、执行计划与注册表一致性
    browser-regression.md       浏览器回归观测、运行要求与结果记录
  terminology/                  术语体系：术语、用词与翻译规则（入口 terminology/README.md）
  architecture/                 架构说明与现行接口，只描述当前真实情况
    backend.md                  Go 后端配置、健康检查、接口定义与本地依赖
    backend-deployment.md       生产部署步骤、环境注入、发布与回滚
    accounts.md                 用户资料、成员关系、部门与个人中心
    authorization.md            全局角色、角色组、授权事务与受控运维
    admin.md                    管理模块、邀请预设、操作审计与私人界面
    activities.md               活动中心、负责人权限与 XCA Pulse
    oidc.md                     身份提供方协议、客户端接入与退出
    oidc-operations.md          客户端、密钥、迁移和退出投递运维
    engineering-quality.md      环境与依赖维护、门禁分级、代码与文档规模阈值、CI 决策
    fonts.md                    字体角色、资源许可、加载与子集生成
    terminal-extending.md       终端命令、会话、外观与交互扩展接口
    home-intro.md               入场会话、短入场、标题、启动输出与中断
    intro-scene.md              入场场景、空间渲染、报告厅与终端投影交接
    site-shell/                  站点框架（入口 site-shell/README.md）
      README.md                 页面来源、源码职责、专题索引与全站验证
      navigation.md             顶栏导航、主题与语言控件、共享 UI 与图标
      footer.md                 页脚内容、标语火焰、构建信息与资产
      context-menu.md           区域菜单、面板动作与提示条
      transitions.md            视图过渡、快照、页面层级、背景与玻璃
      about.md                  关于学社正文、MDC 容器、横幅与加载骨架
      legal.md                  隐私政策与服务条款正文、生效状态与发布核对
  adr/                          独立架构决策与被替代的决策依据，现行实现细节归 architecture/
    0001-three-intro-rendering.md  首页使用 Three.js，保留 DOM、WAAPI 与唯一终端
    0002-unified-identity.md      统一身份与应用会话边界
    0003-oidc-provider.md         身份提供方选型、环境隔离与信任边界
    0004-membership-approval.md   首位成员初始化与邀请预设（历史决策）
    0005-global-admin.md          全局管理员、角色组与邀请审批依据
```

过程材料（审计快照、实施计划）归 `.agents/notes/`，不进 `docs/`。新增专题文档先在本节登记条目和职责，再写作。

## 内容分工

| 内容 | 唯一维护处 |
| --- | --- |
| 全局约束与入口 | 根 `AGENTS.md` |
| 项目定位、主要技术、常用命令与贡献入口 | `README.md` |
| 环境准备、共享依赖、门禁分级、规模阈值、CI 决策 | `docs/architecture/engineering-quality.md` |
| Go 后端配置、健康检查与本地依赖 | `docs/architecture/backend.md` |
| 用户资料、成员关系和个人中心的接口与隐私 | `docs/architecture/accounts.md` |
| 角色组、角色分配与授权事务 | `docs/architecture/authorization.md` |
| 邀请预设、管理操作与审计查询 | `docs/architecture/admin.md` |
| 正式环境升级、全局管理员初始化与恢复命令 | `deploy/RUNBOOK-D4.2.md` |
| 生产部署步骤、环境注入、发布与回滚 | `docs/architecture/backend-deployment.md` |
| 测试层级、注册表与执行计划 | `docs/testing/README.md` |
| 浏览器回归观测、运行要求与结果记录 | `docs/testing/browser-regression.md` |
| 终端现行接口 | `docs/architecture/terminal-extending.md` |
| 首页入场会话、短入场、标题与启动输出 | `docs/architecture/home-intro.md` |
| 入场场景、报告厅与终端投影交接 | `docs/architecture/intro-scene.md` |
| 站点框架（总览、导航、页脚、菜单、过渡、关于学社与法律文本） | `docs/architecture/site-shell/` |
| 隐私政策与服务条款正文、生效状态与发布核对 | `content/pages/legal/`、`docs/architecture/site-shell/legal.md` |
| 字体角色、资产许可与子集生成 | `docs/architecture/fonts.md` |
| 采用的独立架构决策与取舍 | `docs/adr/` |
| 术语、缩写、用词与翻译规则 | `docs/terminology/` |
| 带日期的过程材料 | `.agents/notes/` |

一处事实一处维护，其他位置只链接不复制。README 面向项目用户，不承载 Agent 指令、本地开发路径、共享库同步、字体生成和页面实现清单。维护细节按上表维护，产品介绍不提前承诺未确定的功能。文档随对应能力进入提交。独立提交文档时，只描述该提交包含的事实。未采用的设计写入过程计划，采用后再同步现行接口。目录中的专题划分描述文档职责，不代表源码已经完成模块拆分。

## 写前

- 先确认事实依据。源码、配置、脚本输出优先于既有文档。不确认的内容不写成结论。
- 先查 [术语体系](terminology/README.md) 的对照表。未收录的条目先补表，再使用。一个概念只用一个词，不混用缩写、全称或中英文变体。
- 先确定该文档的单一职责。运行命令、CI 版本、正文内容等已有依据时只链接，不复制。

## 空格与标点

- 汉字与半角字母、数字、单位之间空一格：`Nuxt 4`、`3100 端口`、`1000 upem`、`GB2312 一级常用字`。
- 数字与 `%`、`°` 紧贴。版本号、路径、命令、代码标识符内部不插空格。
- 行内链接与左右文字之间空一格：`详见 [终端扩展接口](terminal-extending.md) 文档。`
- 链接紧邻标点、括号或行首行尾时不加空格：`见（[字体](#字体)）。`
- 行内代码、加粗、斜体只按中西文规则处理，不加额外空格：使用 `UiTerminalPrompt` 组件。
- 中文正文使用全角标点。全角标点前后不留半角空格。英文专名内部的点号、连字符保留。
- 分号与冒号只在确有并列或说明关系时使用。不写 `名称：项目；项目；项目` 这类多项长串，改用列表或独立句子。一句里出现两处或更多 `；`、`：` 时先拆分。独立的意思用句号分开，不把多个独立句子串联成一句。中文注释按独立句断句，不沿用英文注释的分号。
- 中文引号用双引号“内容”和单引号‘内容’，不用「」或英文引号。
- 标题的 `#` 是 Markdown 语法：`#` 后恰好一个空格，不把 `#` 当作中西文间距的对象。
- 日期写 `2026-10-25`。时间写 `14:30`。区间写 `100–900`。数字一律半角。

## 用词与语气

禁止比喻、营销和无法核实的模糊表达。能写对象、数量、条件或结果时，不写程度词。禁用词、抽象词与改写对照以 [术语、缩写与用词对照](terminology/terms.md) 为唯一来源。

- 不写“我们”“你可以”等对话口吻。规范条文用祈使句或“必须/应当/可以”，事实用陈述句。
- 不写“未来可能”“大概”“或许”代替未知。未知就写“未验证”，并给出验证方式。
- 不用“首先/其次/最后”凑结构。段落按事实关系组织。
- 加粗与“必须”只留给改变行为的分句。处处强调等于没有重点。

## 结构

- 每篇一个一级标题。标题层级连续，不跳级。标题写主题，不写“概述”“其他”。
- 先结论后依据。段落一个主题，列表只放并列项，步骤用编号。
- 一段只讲一件事。多个并列项或多个阶段不压进同一段，超过三句或需要回看的段落按主题拆开。
- 表格用于对比和映射。代码块标注语言。命令、路径、符号用行内代码。
- 仓库内链接用相对路径，外部链接用完整 URL。链接文字说明目标，不写“点击这里”。
- 不重复其他文档的规则和清单。用链接指向唯一维护处。
- 文档元数据用英文书写，正文保持中文：标题下一行以 `Status: adopted`、`Status: historical` 等值标注状态。历史文档标注 `Status: historical` 并给出替代文档，不机械删除有设计依据的记录。
- 计划、审计、验证快照写明日期，不写成长期规范。
- 正文不写“已实现”“即将支持”等状态标注。状态由源码、脚本和门禁承载，文档只描述当前事实。
- 现行事实不写日期和时间。带日期的观测、基线和验证记录归 `.agents/notes/`，docs 只描述当前状态。

## 格式与验证

- Markdown 由 Prettier 与 `prettier-plugin-markdown-compact-tables` 插件格式化：正文换行保留（`proseWrap: preserve`），表格单元格两侧各留一个空格，不对齐列宽。
- 文件使用 UTF-8、LF、末尾换行。空行分隔标题、段落、列表、代码块和表格。
- 写完运行 `bun run format:check`、`bun run check:docs` 与 `bun run check:budgets`。链接目标与禁用表述由 `check:docs` 机械校验，术语一致性仍需人工核对。
- 单个子目录 `AGENTS.md` 应当不超过 100 行，硬上限 120 行。超限先拆分职责，不调高阈值。
