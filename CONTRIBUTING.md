# 参与开发

本文只写「怎么在这个仓库里改东西」。产品是什么、怎么用，看 `README.md`；设计与存储布局，看 `docs/`。

## 环境

| 需要 | 用途 |
|---|---|
| Windows 10 / 11 x64 | 唯一目标平台。链接是 junction、锁是 `LockFileEx`、路径判等用文件句柄，Linux 上跑不出真实结论 |
| Go 1.26+ | 版本以 `go.mod` 为准 |
| Python 3 | 两套端到端脚本用它解析 JSON |
| NSIS 3（可选） | 只在打安装包时需要：`winget install --id NSIS.NSIS -e` |

## 常用命令

```bash
./build.sh            # bin/SkillM.exe（桌面应用）
./build.sh cli        # bin/cli/skillm.exe（脚本与 CI 用）
./build.sh dev        # bin/dev/skillmui.exe（浏览器预览壳）
./build.sh setup      # 追加安装包，需要 NSIS
./build.sh all        # 程序 + CLI + 预览壳

go test ./...                    # 单元测试
go vet ./...                     # 静态检查（CI 还会带 desktop,production 标签再跑一遍）
gofmt -l .                       # 必须为空
bash tools/e2e/e2e-contract.sh   # CLI 契约，194 项
bash tools/e2e/e2e-fixes.sh      # 修复回归，12 项
```

端到端脚本各自构建被测二进制到临时目录、使用独立的 `LOCALAPPDATA`，不会碰你本机的配置与仓库。

## 加一个命令

命令由 `internal/cli/registry.go` 的登记表驱动，**没有第二处需要同步的清单**：

1. 在 `registry.go` 加一行 `command{path, syn, text, planHint, run, noUI}`。
2. 在 `handlers.go` 写它的函数（一命令一函数，`c.need(n, usage)` 让用法错误与帮助页同一句话）。
3. 需要预演的命令把 `planHint` 写上——`apply` 缺 `--plan` 时直接报用法错误。

然后这些会自动跟上，不要手写副本：`--help`、组页、`help commands`、根用法列表、`cmd/skillmui` 的命令白名单、e2e 的帮助页循环、`help_test.go` 的一致性断言。只有需要整仓迁移或删除的命令标 `noUI`（例如 `repo move`、`repo apply`），理由写在那一行旁边。

## 加一个工具适配器

内置适配器是一份 JSON（`internal/adapter/data/*.json`），用户自定义的放在 `%LOCALAPPDATA%\skillm\adapters\`。字段含义见 `docs/技术方案.md`。**不要写机器绝对路径**：目录用 `%VAR%` 模板，`tools/mock` 与内置适配器都遵守这条，`mockdata_test.go` 会拦住开发机路径。

写新适配器时必须遵守两条：

- **`verified` 两级分开填。** `adapter` 表示「这份声明在我们的扫描/链接逻辑上跑通了」，`tool` 是「真实工具确实加载了结果的日期」。只验证了前半段就把后半段留空——把「已链接」写成「已生效」是这个项目最容易犯也最难发现的错。`verified.tool` 只接受 `YYYY-MM-DD`，写 `"tested"` 会被 schema 拒绝。
- **声明一个字段不等于实现了它。** `projectDirs`、`disable.mode=config`、`link.preferred=copy` 都是「已声明、未执行」的字段：引擎必须在 `deferred` 里把它们说出来，而不是静默忽略。加这类字段时，同时改 `deferredByThisVersion` 与 `docs/cli.md` 的「未落实」说明。

## 改动的顺序

1. 改文档（`docs/` 或 `README.md` 里对行为的描述）。
2. 改 `internal/`。
3. 同步 `web/`。

反过来的话，文档会变成事后追认，通常就没人改了。

## 代码约定

- **路径判等只有一个入口**：`util.Canonical`（跟链接、展开 8.3 短名）与 `util.DirKey`（卷序列号 + 文件索引）。不要用 `strings.ToLower` 拼前缀来判等或判包含；判断「A 在 B 里面」用分段比较（`insideDir`），不要拼 `dir + "\\"`。
- **写文件走 `util.WriteJSONAtomic` / `WriteTextAtomic`**：私有临时名 → fsync → rename，不产生半截文件。
- **错误码进登记表**：`internal/codes` 里没有的码不要就地造，`help codes` 是从登记表生成的。
- **不要新增 `map[string]any`**：命令结果都是 `internal/engine/out.go` 里的具名类型，`maptype_guard_test.go` 会拦（白名单里那几条写了理由）。
- **业务错误用 `engine.BizError`**，带码、可带 hint；提示用 `model.Warning`，不要混用。

## 测试

- 新增行为配测试。修 bug 先写能复现的用例。
- 测试不许读写真实的 `%LOCALAPPDATA%\skillm`：用 `t.Setenv("LOCALAPPDATA", t.TempDir())`。
- 涉及 junction 的用例用 `internal/wop` 建链接，不要 shell 出去调 `mklink`。
- 断言失败信息写清「期望什么、实际什么」，CI 日志里只有这一段可看。

## 提交信息

`type(scope): 中文摘要`，与现有历史一致：

```
fix(engine): 投影被外部删掉后不再把账本卡死
refactor(cli): 命令登记表取代 dispatch 的嵌套 switch
docs: 补术语表，统一接入/检查点/预演三个词
```

`type` 用 `feat` / `fix` / `refactor` / `docs` / `chore` / `test`；`scope` 用包名（`engine`、`cli`、`adapter`）或 `cmd` 下的命令名。正文说**为什么**，改动本身看 diff 就够。

## 发版

版本号只有一处手写：仓库根的 `VERSION`。另外两处副本（`wails.json` 的 `productVersion`、`installer.nsi` 的 `!define VERSION`）由 `internal/version` 的单测校验，漏改一处 `go test ./...` 就失败——不要靠记性。

```bash
echo 0.3.0 > VERSION
# 同步 wails.json 的 productVersion 与 installer.nsi 的 !define VERSION
git commit -am "chore: 0.3.0"
git tag v0.3.0
git push origin main --tags
```

标签必须等于 `v` + `VERSION` 的内容，且标签所在提交必须在 `main` 上，否则 `.github/workflows/release.yml` 在第一步就失败——那时还没花掉构建时间。之后它跑单测、`./build.sh setup`、算 SHA-256、建 Release，产物是安装包 + `SkillM.exe` + `SHA256SUMS.txt`。

发布正文由两段拼成：`.github/release-notes.md`（安装与校验说明，改它要像改代码一样评审）和 GitHub 自动生成的变更列表。后者按提交与 PR 标题生成，所以提交信息别只写「fix」。

只想验证流水线有没有被改坏，用 Actions 的 `Release` → `Run workflow`：全流程照跑，只上传 artifact，不建 Release。

没有代码签名证书，用户首次运行会撞 SmartScreen。这是已知状态，不是回归；发布说明里已写明绕法，不要把它当 bug 反复报。

## 不要入库的东西

`bin/`、`build/out/`、`*.exe`、`.workbuddy/`、`docs/prototype/shots/` 等过程产物已在 `.gitignore` 里。判据三条：有没有文档引用、能不能再生成、是不是交付件。截图一律只留本地。

## 许可证

提交即表示同意以 MIT 许可证（见 `LICENSE`）分发你的贡献。
