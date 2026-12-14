# 首页入场

Status: adopted

本文描述首页入场会话、短入场、主标题粒子字标、副标题轮播、启动输出与中断流程。空间场景、报告厅与终端投影交接见 [入场场景](intro-scene.md)。命令和会话接口见 [终端扩展接口](terminal-extending.md)，导航、主题与共享玻璃样式接入见 [站点框架](site-shell/README.md)。文档职责独立，源码由首页组件与入场特性模块共同承担。

## 源码职责

| 位置 | 职责 |
| --- | --- |
| [HeroSection.vue](../../app/components/home/HeroSection.vue) | 创建并注入会话服务、标题与副标题组合、场景与终端视图 |
| [HeroTitle.vue](../../app/components/home/HeroTitle.vue)、[HeroParticleWordmark.vue](../../app/components/home/HeroParticleWordmark.vue) | 编排欢迎语、粒子汇聚与完成态字标 |
| [particle-title.ts](../../app/components/home/particle-title.ts) | 采样字标像素、生成粒子并计算汇聚轨迹 |
| [useHeroSubtitle.ts](../../app/components/home/useHeroSubtitle.ts)、[subtitle-typist.ts](../../app/components/home/subtitle-typist.ts)、[useTypewriterCursor.ts](../../app/components/home/useTypewriterCursor.ts) | 副标题轮播、打字节奏与共享固定长度光标的字形定位 |
| [useIntroPresentation.ts](../../app/features/intro/presentation/useIntroPresentation.ts) | 组装运行时与生命周期，公开入场状态和方法 |
| [intro-runtime.ts](../../app/features/intro/presentation/intro-runtime.ts) | 入场状态容器、共享服务组装与可暂停等待能力 |
| [intro-sequence.ts](../../app/features/intro/presentation/intro-sequence.ts) | 会话入口、跳过与重播、生命周期、视口与偏好中断 |
| [intro-scene-entry.ts](../../app/features/intro/presentation/intro-scene-entry.ts) | 场景分镜选择、启动输出、逐行横幅与终端归位 |
| [IntroSkipHint.vue](../../app/features/intro/components/IntroSkipHint.vue) | CA 阶段的跳过提示条，复用共享 `UiToast` |
| [intro-session.ts](../../app/features/intro/core/intro-session.ts)、[intro-entry.ts](../../app/features/intro/core/intro-entry.ts)、[intro-playback.ts](../../app/features/intro/core/intro-playback.ts) | 会话入口判定、快捷键、短入场及动画冻结、取消与暂停 |
| [intro-graphics.ts](../../app/features/intro/core/intro-graphics.ts)、[intro-flat.ts](../../app/features/intro/presentation/intro-flat.ts) | 硬件渲染能力探测与上下文释放，以及无 GPU 设备的二维标识分镜 |
| [timing.ts](../../app/features/intro/core/timing.ts)、[boot-script.ts](../../app/features/intro/presentation/boot-script.ts) | 节奏倍率、交接进度与启动日志顺序 |
| [intro-session.client.ts](../../app/plugins/intro-session.client.ts) | 在路由跳转前记录本次会话的入口地址 |

场景尺度、节奏倍率和投影阈值由 [入场场景](intro-scene.md) 的源码维护，不在文档另设数值表。`intro-runtime` 直接引用 `CaIntroMark` 的组件类型，`HeroSection` 经入场模块公开入口与终端公开入口组装。入场模块依赖终端，终端不反向依赖入场模块，两侧共用的玻璃刷新与动效时长位于 `app/utils/`。当前不对外提供入场扩展插件接口。

## 启动与会话

完整入场按浏览器标签页会话授予。`intro-session.client.ts` 在首次文档加载、路由跳转前记录入口地址并写入 `sessionStorage` 的 `xca-intro-session`，只有入口页是首页时才播放完整入场，每个文档至多一次。插件只导入 `intro-session` 叶子模块，不把入场展示与标识组件带入客户端入口。

同一标签页内的刷新、与其他页面的往返和客户端路由返回使用短入场。顶栏及语言、主题控件直接呈现，标题与终端依次从下方进入，终端带轻微缩放并使用共享缓动减速到位，不挂载空间场景或播放启动日志。

新标签页不具备该会话记录，因此重新播放完整入场。入口页不是首页时本次会话已完成入口判定，之后进入首页同样使用短入场。存储不可用时入口判定只在当前文档内有效，刷新后重新播放。

客户端路由返回保留会话、命令输出和草稿。`xca intro` 重播前复用 `Session.resetWelcome` 恢复初始输出，保留命令历史、身份、目录和外观。重播、跳过和展开共用唯一的真实 TerminalHost，不创建替代终端或第二份会话。

短入场期间页面保持可交互，不设置全局入场标记、不挂载全屏遮罩，也不显示跳过动画控件。导航、主题切换与命令输入可与短入场并行。离开首页会取消旧动画，展开终端会先结束短入场再执行展开，视口或减少动画偏好变化会恢复稳定布局。入场背景不接收指针事件，完整入场归位时显示的导航也不等待动画结束。

首页画布与入场遮罩复用同一份背景底色及渐变定义，渐变按视口定位，首帧、CA 绘制和终端交接保持背景连续。场景雾化读取首页已解析的画布底色，沿用深浅色与系统配色的现有解析结果。

减少动画偏好下自动跳过空间入场，主动重播仍展示可读的启动消息与 ASCII，省略位移和缩放。文字阅读节奏独立于空间动画时长。`public/intro-gate.js` 在首帧前设置首页入场状态，避免正常布局提前闪现。入场状态仅在首页设置。

没有可用 GPU 的设备改播二维入场。它在动态导入渲染模块前探测 WebGL2，要求浏览器不报告重大性能告警；拒绝创建上下文、探测受阻或渲染模块初始化失败都走该路径。二维入场从容描边并填充原版 CA 标识，不绘制下方横线。终端在最终位置淡入并接同一份启动日志与 ASCII，不模拟穿城镜头、不创建替身终端。跳过、减少动画与离开首页的终态与空间入场一致。

首次完整入场和手动重播会在入场的 brand 阶段、标题随页面显现时开始逐字呈现 `home.heroWelcome` 欢迎语，并延续到终端就绪。随后，随主题明暗变化的单色短划汇聚成实心字标。窄屏使用更细的粒子采样间距，欢迎语和字标共用标题区，阶段切换不改变布局。重播因此重新运行打字机，而不是在入场结束后才补打欢迎语。粒子画布使用 CSS 坐标绘制，每帧以物理像素清空完整缓冲区，避免非整数像素倍率在画布边缘留下残影。

刷新页面、从其他页面返回首页或启用减少动画偏好时，标题直接显示完成态粒子字标，不闪现欢迎语，也不启动粒子画布。副标题在字标落定后显示。

副标题从 `app/data/hero-subtitles.json` 读取双语轮播语句，不加粗或使用强调色。长句的逐字间隔比短句略短，词尾、分句和句末依次停顿更久。光标水平位置按字形度量移动，长度使用共享的固定字号比例；折行时直接移到下一行。轮播句长短不同时首行留在较高变体预留的位置，换句不重新居中打字机与光标。减少动画偏好下直接显示完整副标题并隐藏光标。

开始使用终端不会打断主标题的欢迎语或粒子汇聚。副标题打完当前句后暂停轮播并隐藏光标；若尚未开始，则在字标落定后打完首句再暂停。点击终端外部可恢复轮播，移出指针不恢复。手机上副标题按两种语言中较高的一侧占位，切换语言不推动下方终端。

## 启动输出

空间退场由实际输出驱动。`boot.start` 开始日志并保留空间运动，补充推进在起止两端的速度与加速度归零。`boot.content` 等镜头到达后显示，触发道路与报告厅退场、页面显现及终端归位。日志和进度条按可暂停的动画时钟推进，掉帧时不补播过期刻度。归位和场景淡出完成后卸载场景，最后一行 `boot.ready` 与 100% 同时显示，随后逐行输出欢迎字符画和文字。

二维入场不等待空间归位，因此缩短最后一条日志前的间隔。

标题栏的启动文字由共享标题栏绘制，底部状态的启动文字与帮助提示共用连续的交叉淡化，不随 `ready` 直接替换节点。控件的键盘与无障碍状态立即切换，视觉过渡及减少动画处理见 [终端扩展接口](terminal-extending.md)。

## 中断

入场期间在 700 毫秒内连续独立按下三次空格可跳过动画，长按重复、组合键、IME 和可编辑控件中的空格不计数，其他按键会重置计数。Escape 和跳过按钮共用平滑跳过流程。该流程冻结现有场景，取消后续输出，再从终端当前投影过渡到正常布局，同时淡出场景。终端尚不可见时直接在最终位置淡入。减少动画偏好下直接恢复可读布局。

空间场景准备期间，中央载入文字保持清晰，末尾三点依次跃起，表示等待而不展示进度。减少动态效果时不播放点状动画。载入报告退出、CA 标识绘制完成后才显示跳过提示：桌面端显示键盘提示，二维入场同样等到标识绘制完成；关闭提示不会跳过动画。触屏端显示带“跳过动画”操作的提示条，不提供单独关闭入口，并一直保留到启动输出接管。进入启动输出后，由终端标题栏的跳过按钮接替。

CA 绘制阶段被打断时，空间场景随归位过渡淡出，但终端不跳到完成态。场景淡出完成后先卸载渲染器，再播放文字，避免软件渲染器继续绘制已隐藏的 WebGL 场景。

停靠期间终端保持交接屏，字符画与命令行保持隐藏，已打印的启动日志随终端归位，尚无日志时不显示空闲进度条。归位完成后才由 `playBrand` 逐行打印，不预先闪出完成态。

跳过流程继续调用同一个 `playBrand`，沿用第二屏的既有节奏与呈现，命令行在打印期间保持隐藏，字符画与欢迎文案逐行显现后才进入就绪态。跳过因此只省略空间场景，不省略文字入场。重播、卸载与视口变化取消同一组动画与异步任务，仍给出确定终态。

视口尺寸改变时结束入场并恢复正常布局。偏好变化、跳过和卸载取消同一组动画、异步任务与绘制。暂停与恢复不创建第二条时间线。

## 验证

短入场、启动输出与标题的浏览器入口为 `tests/e2e/intro/home-entry.spec.ts`、`tests/e2e/intro/terminal-intro-continuity.spec.ts` 与 `tests/e2e/home/hero-typewriter.spec.ts`。场景、报告厅与终端投影回归见 [入场场景](intro-scene.md#验证)。检查方式见 [工程质量规则](engineering-quality.md#分级与执行责任)，自动化结果不等同最终视觉验收。
