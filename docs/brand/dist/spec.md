# skillm · 书脊 / THE SPINES
## 标志规范 02 · 2026.12（五本在架）

> 单一几何源：`docs/brand/gen.py` → `dist/*.svg` + `web/logo.svg` + `web/logo-small.svg`。
> 手改 SVG 之前先改 `gen.py`，否则下一次重跑就丢了。

---

## 1. 母题

六根书脊，共基线 86。五本在架，宽 **12 / 7 / 13.5 / 8 / 11**，缝一律 2.4。

第六根倾出 14°，**只有它**用朱红。

五本在架、一本被取用——这是「一份内容，多个工具共用」的唯一一张图。
倾斜是整枚标唯一的变量；朱红是整枚标唯一的第二种颜色。

## 2. 资产

| 文件 | 用途 | 说明 |
|---|---|---|
| `dist/mark.svg` | 完整版 | ≥42px，五本 + 一倾出 |
| `dist/mark-mono.svg` | 单色版 | 丝印 / 烫印 / 单色印刷 |
| `dist/mark-reverse.svg` | 反白版 | 深底、彩色底 |
| `dist/mark-icon.svg` | 简版 | ≤32px，两本在架 + 一本倾出 |
| `dist/mark-icon-reverse.svg` | 简版反白 | 深底小尺寸 |
| `dist/safe-zone.svg` | 安全区 | 隔离带 = 短边 × 1/4 |
| `web/logo.svg` | 应用图标板 | 纸色圆角板（R21）+ 完整版，标占 68%；1024 / 128 / 64 用它 |
| `web/logo-small.svg` | 小尺寸图标板 | 同板 + 简版，标占 66%；favicon、ico 的 16 / 32 / 48 层用它 |

`build/make-icons.sh` 由这两个板派生 `favicon.png`、`appicon.png`、`appicon.ico`（16/32/48 简版 · 64/128/256 完整版）、`rsrc_windows_amd64.syso`。

## 3. 色彩

| 角色 | HEX | 用途 |
|---|---|---|
| 纸 Paper | `#F4F1EA` | 底、反白时的书脊 |
| 墨 Ink | `#16171A` | 结构，五根在架的书脊 |
| 朱 Vermilion | `#E23D1B` | **只给被取用的那一本**，全标最大面积占比 ≤ 13% |
| 石墨 Graphite | `#6F6B62` | 次级文字与标注，不进标志 |

两色封顶。不加渐变、不加投影、不加内发光。

## 4. 尺寸

| 场景 | 尺寸 | 版本 |
|---|---|---|
| 桌面图标 | 1024 / 256 / 128 | 完整版板 |
| 桌面图标（小层） | 64 | 完整版板（临界） |
| 任务栏 / 标签页 / ico 16–48 | 16 / 32 / 48 | **简版板** |
| 顶栏 | 26 | **简版**（裸标，无板） |
| 印刷最小 | 12 mm | 完整版 |

**42px 是完整版的下限**：缝 2.4 单位 = 标宽的 2.4%，42px 时才够 1 px。低于这个数，五道缝会糊成一条黑块，必须换简版（两本在架 + 一本倾出，缝宽到 5 / 8 单位）。

32px 用完整版不是「有点糊」，是**结构性失效**：最窄的一本只剩 2.2 px、缝 0.77 px。

## 5. 六条不可破

1. **锐角** R=1.2。圆角超过书脊宽的 1/8 就成胶囊，整枚标立刻退化成普通 UI 图标。
2. **共基线**，倾角 ≤16°。再大就成了「随手一放」，不是「立在架上」。
3. **不等宽**。任何一根都不能是另一根的整数倍；等宽即柱状图。
4. **等缝**。缝 2.4，只有末位倾出前留 2.2——**不能为省宽度让倾斜本叠在邻居上**，一叠就黏成一块。
5. **只一处朱红**。第二个色块一出现，「正在使用」的含义就散了。
6. **纯平色**。渐变 / 投影 / 发光一律不许。

## 6. 组合

- 横排：标 46px / 字 36px / 间距 13，**底边对齐**（标落在字标的基线上，不居中）。
- 字标：`skillm` 全小写，Inter / 思源黑，600–650，字距 −0.028em。
- 反白：书脊换纸色，朱红不动。深底上不要给朱红加亮。

## 7. 禁用

- 换色（尤其是换成蓝 / 紫渐变）
- 改成等宽、等高的柱状图
- 把倾角加大到 20° 以上，或让两本同时倾斜
- 加圆角、加投影、加描边
- 在 ≤32px 使用完整版
- 打乱六根的宽窄顺序（固定为 12 / 7 / 13.5 / 8 / 11，末位倾出）
- 在架本数再加到 6 本以上：画布固定 100，再加就必然把缝压到 ≤2

## 8. 几何参数

```json
{
  "canvas": 100,
  "baseline": 86,
  "corner_radius": 1.2,
  "lean_deg": 14,
  "spines": [
    {"x": 5.665,  "y": 24.274, "w": 12,   "h": 56},
    {"x": 20.065, "y": 18.274, "w": 7,    "h": 62},
    {"x": 29.465, "y": 28.274, "w": 13.5, "h": 52},
    {"x": 45.365, "y": 22.274, "w": 8,    "h": 58},
    {"x": 55.765, "y": 26.274, "w": 11,   "h": 54},
    {"x": 68.965, "y": 24.274, "w": 12,   "h": 56, "lean": 14}
  ],
  "icon": [
    {"x": 12.603, "y": 26.032, "w": 20, "h": 54},
    {"x": 37.603, "y": 18.032, "w": 12, "h": 62},
    {"x": 57.603, "y": 22.032, "w": 16, "h": 58, "lean": 14}
  ]
}
```

倾出的那本绕**底边中点**旋转（`rotate(14 74.965 80.274)`），所以它最先着地，不会浮起来。

## 9. 在架本数：5 为正式，3 为备选

3 本在架（宽 15 / 9 / 16，缝 3–7，外框 67×63）是上一版。换成 5 本后密度更像仓库，
代价是完整版可用下限从 33px 抬到 42px——所以小尺寸必须切简版，图标也必须分两套板。

| | 5 本（现行） | 3 本（备选） |
|---|---|---|
| 在架宽度 | 12 / 7 / 13.5 / 8 / 11 | 15 / 9 / 16 |
| 最小缝 | 2.2 | 3 |
| 外框 | 89 × 63 | 67 × 63 |
| 完整版下限 | 42 px | 33 px |
| 430px 观感 | 更像书架，偏轻 | 三块面，更重 |

```bash
python gen.py                                  # 5 本，写 dist/ 与 web/logo*.svg
SHELF=3 OUT=dist/_shelf3 python gen.py         # 3 本，只写备选目录，不动 web/
```

3 本版存档在 `dist/_shelf3/`。切换正式版本后需要重跑 `build/make-icons.sh` 与 `build.sh`，
否则图标板和 exe 里的资源还是旧几何。

---

## 10. 图标的两个层级（踩过两次坑）

任务栏/标题栏/Alt-Tab 上的图标有**两条独立的链路**，任一条断掉都会显示系统占位图
（白框里一块蓝）。上一轮只修了第一条，看起来毫无变化。

| 层级 | 谁负责 | 断掉的后果 |
|---|---|---|
| ① 文件图标 | exe 的 `RT_GROUP_ICON`（ico 帧格式） | 资源管理器里显示占位图 |
| ② 窗口图标 | 窗口类 `wc.Icon` / `WM_SETICON` | **运行中的窗口**、任务栏按钮、Alt-Tab 显示占位图 |

### ① ico 的帧格式

Windows 的 GRPICON 只对 **256×256** 这一档可靠支持 PNG 压缩帧；
**16 / 32 / 48 / 64 / 128 必须是传统 DIB 帧**（BITMAPINFOHEADER + BGRA + 1bpp AND 掩码）。

把全部尺寸都写成内嵌 PNG，结构检查完全正常（帧数、偏移、字节数都对），
但 Shell 用 `ExtractIconEx` / `LoadImage` 取小图标时会失败，Windows 直接退回
**系统默认的「窗口」占位图标**（白框 + 蓝色内容区）——看上去就像"logo 根本没换"。

现行做法：`tools/icon/mkico`（Go，无第三方依赖）在 `size < 256` 时自己拼 DIB，
256 继续内嵌 PNG。`build/make-icons.sh` 调用它。

### 验证方法

```bash
# 1) 结构：帧格式、尺寸、id 映射
python - <<'PY'
import struct
d=open('bin/skillm-desktop.exe','rb').read()   # 或 build/appicon.ico
# 见 tools/icon/icoprobe 的输出更省事
PY

# 2) 真机：让 Windows 自己画一遍 16/32，导出 PNG 肉眼看
go run ./tools/icon/icoprobe bin/skillm-desktop.exe docs/brand/dist
```

`tools/icon/icoprobe` 会打印 `ExtractIconEx` 报告的图标数，并把系统渲染结果写成
`win-small.png`（16px）/`win-large.png`（32px），洋红为透明区底色。
现行结果见 `icon-win-16.png` / `icon-win-32.png`。

改完图标后如果资源管理器仍显示旧图标，是 Shell 的图标缓存：`ie4uinit.exe -show`
刷新；顽固时重启 explorer.exe。浏览器标签页的 favicon 走另一套缓存，
`web/index.html` 里带了 `?v=3` 强制失效。


### ② 窗口图标：Wails 根本没用我们的图标

Wails v2 的 `winc.RegisterClass` 把窗口类图标写死成 `IDI_APPLICATION`（32512），
之后只调用一次 `SetIcon(0, ico)`，而 `ico` 来自
`LoadIcon(instance, MAKEINTRESOURCE(winc.AppIconID))`，生产构建下 `AppIconID = 3`；
go-winres 却把图标组编成 **ID 1**（`rs.SetIcon(winres.ID(1), icon)`，不可配置）。
于是取不到 → 返回 error → Wails 静默跳过 → 窗口停在类图标 `IDI_APPLICATION`。

在 `icon_windows.go` 里接管：等类名为 `wailsWindow` 的窗口出现后

1. `WM_SETICON` 设 `ICON_BIG` / `ICON_SMALL`；
2. `SetClassLongPtr(GCLP_HICON / GCLP_HICONSM)` 改类图标，后续新建的同类窗口也跟着变。

按**类名**找窗口，不要按"第一个可见窗口"——进程里还有 WebView2 的
`Chrome_WidgetWin_*` 顶层窗口和错误对话框，按顺序取会拿错句柄。

### 验证窗口图标（唯一可信的办法）

```bash
go build -o /tmp/winicon.exe ./tools/icon/winicon
/tmp/winicon.exe list <pid>              # 看窗口类名、WM_GETICON 是否有值
/tmp/winicon.exe <pid> docs/brand/dist   # 导出系统实际绘制的 16/32 图标
```

现行结果：`window-16.png` / `window-32.png`，两枚都是品牌标（此前是白框蓝块）。
