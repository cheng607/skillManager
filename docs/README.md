# docs · 文档索引

仓库里的说明文档都在这里。代码本身看 `README.md`（仓库根），本文档只说明「哪份文档回答什么问题」。

## 主文档（按阅读顺序）

| 文档 | 回答的问题 | 版本 |
|---|---|---|
| [`需求分析报告.md`](需求分析报告.md) | 为什么要做、做什么、不做什么；功能清单与验收口径 | v0.2 |
| [`技术方案.md`](技术方案.md) | 怎么实现：仓库布局、链接模式、事务与检查点、错误码 | v1.0 |
| [`交互设计.md`](交互设计.md) | 界面长什么样、四屏信息结构、视觉语言与响应式规则 | v0.5 |
| [`cli.md`](cli.md) | 命令行怎么用：全部命令、过滤语义、退出码、事件流、存储布局、崩溃恢复 | — |

三份文档与代码同步演进：改行为先改文档，再改 `internal/`，最后同步前端。

## 视觉资产

### `brand/`

品牌标的完整推导链，从草稿到可交付。

| 路径 | 内容 |
|---|---|
| `brand/gen.py` | **唯一几何源**。所有 SVG 由它生成，手改 SVG 前先改这里 |
| `brand/dist/spec.md` | 标志规范：母题、比例、安全区、颜色、小尺寸适配 |
| `brand/dist/*.svg` · `*.png` | 交付件：`mark.svg`（主标）、`mark-mono`、`mark-reverse`、`mark-icon*`、`safe-zone`，以及图标各档位 PNG |
| `brand/dist/_shelf3/` | 备选方案（三本在架版），现行方案为五本，保留供对照 |
| `brand/archive/` | 过程档案：需求简报、母题推导、书脊对比图、`motif-probe/` 探针页 |
| `brand/sheet02.html` · `poster.png` | 标志藤图与海报 |

`web/logo.svg`、`web/logo-small.svg`、`web/favicon.png`、`build/appicon.*` 都由 `gen.py` + `build/make-icons.sh` 派生，不要单独手改。

### `prototype/`

界面原型与验证截图。

| 路径 | 内容 |
|---|---|
| `prototype/index.html` | 完整交互原型（静态 HTML，可直接浏览器打开） |
| `prototype/shots/` | 逐轮验证截图：四屏、批量选择、深色模式、窄窗适配、图标落地、分组叠卡 |
| `prototype/archive/` | 早期版式变体（`_v1-matrix`、`_v2-repo`） |

截图是验收证据，不是设计稿——真实界面以 `web/` 为准。
