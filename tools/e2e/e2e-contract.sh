#!/usr/bin/env bash
# End-to-end check for the CLI-contract fixes:
#   1. documented flags (--group/--state/--q, --dry-run, --yes, --help)
#   2. exit codes (0/1/2/3) match the documentation
#   3. frontmatter block scalars are folded, nested keys stay nested
#   4. repo init refuses to use the working directory silently
#   5. web shell accepts tool adapter show/test like the CLI does
#   6. apply without --plan is a usage error, not a stale plan
#   7. verify rejects an unknown tool; skill add --git validates the remote/ref
# Everything runs inside a throwaway LOCALAPPDATA; the real repo is untouched.
set -u

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
ROOT=$(mktemp -d) || exit 1
# 被测产物默认建在本次临时目录里（随 ROOT 一起删），bin/ 只保留发行用的 SkillM.exe。
BIN=${BIN:-$ROOT/bin}
SKILLM="$BIN/cli/skillm.exe"
UI="$BIN/dev/skillmui.exe"
if [ ! -x "$SKILLM" ] || [ ! -x "$UI" ]; then
  echo "  building cli + dev shell into $BIN ..."
  OUT="$BIN" bash "$REPO_ROOT/build.sh" dev >/dev/null || exit 1
fi
export LOCALAPPDATA="$ROOT/la"
mkdir -p "$LOCALAPPDATA"
pass=0
fail=0

ck() { # name got want
  if [ "$2" = "$3" ]; then pass=$((pass + 1)); echo "  ok   $1";
  else fail=$((fail + 1)); echo "  FAIL $1: got [$2] want [$3]"; fi
}
ckc() { # name haystack needle
  case "$2" in *"$3"*) pass=$((pass + 1)); echo "  ok   $1";;
    *) fail=$((fail + 1)); echo "  FAIL $1: [$2] does not contain [$3]";; esac
}
run() { out=$("$@" 2>/dev/null); rc=$?; }
jget() { printf '%s' "$1" | python -c "import sys,json;d=json.load(sys.stdin);print(eval('d'+sys.argv[1]))" "$2" 2>/dev/null; }

echo "== 1. help =="
run "$SKILLM" --help
ck "skillm --help rc" "$rc" 0
ckc "help mentions exit codes" "$out" "退出码"
run "$SKILLM" skill add --help
ck "skillm skill add --help rc" "$rc" 0
ckc "command help shows usage" "$out" "skill add <文件夹"
run "$SKILLM" help exits
ck "skillm help exits rc" "$rc" 0
run "$SKILLM" help commands --json
ck "help commands rc" "$rc" 0
# 每个登记的命令都必须有自己的 --help 页：漏写帮助就是命令在文档里不存在。
# 列表来自二进制本身（help commands --json），不是脚本里抄的一份。
CMDS=$(printf '%s' "$out" | python -c "import sys,json;[print(' '.join(c['path'])) for c in json.load(sys.stdin)['data']['commands']]" 2>/dev/null)
ck "help commands lists the table" "$([ -n "$CMDS" ] && echo yes)" "yes"
for p in $CMDS; do
  run "$SKILLM" $p --help
  ck "help page for [$p]" "$rc" 0
done
run "$SKILLM" --bogus
ck "unknown flag rc" "$rc" 2

echo "== 2. repo init safety =="
mkdir -p "$ROOT/cwd" && cd "$ROOT/cwd" || exit 1
run "$SKILLM" repo init
ck "repo init without --path rc" "$rc" 2
if [ -e "$ROOT/cwd/.skillm" ]; then
  fail=$((fail + 1)); echo "  FAIL repo init created .skillm in the working directory"
else pass=$((pass + 1)); echo "  ok   working directory left alone"; fi

R="$ROOT/repo"
run "$SKILLM" repo init --path "$(cygpath -m "$R")"
ck "repo init --path rc" "$rc" 0
mkdir -p "$ROOT/here" && cd "$ROOT/here" || exit 1
run "$SKILLM" repo init --here
ck "repo init --here rc" "$rc" 0
run "$SKILLM" repo init --path "$(cygpath -m "$R")"
ck "repo re-init rc" "$rc" 0

echo "== 3. frontmatter =="
mkdir -p "$ROOT/src/deck"
printf -- '---\nname: deck\ndescription: >-\n  Use this when the user\n  wants a slide deck.\nmetadata:\n  author: me\n---\n# deck\n' > "$ROOT/src/deck/SKILL.md"
run "$SKILLM" skill add "$(cygpath -m "$ROOT/src/deck")" --yes
ck "skill add --yes rc" "$rc" 0
ck "skill add --yes applied" "$(jget "$out" "['data']['applied']")" "True"
if [ -f "$R/deck/SKILL.md" ]; then pass=$((pass + 1)); echo "  ok   --yes copied the folder into the repo";
else fail=$((fail + 1)); echo "  FAIL --yes did not copy"; fi

run "$SKILLM" skill list --q deck
ck "list description folded" "$(jget "$out" "['data']['skills'][0]['description']")" "Use this when the user wants a slide deck."
run "$SKILLM" skill show deck
ck "show description folded" "$(jget "$out" "['data']['frontmatter']['description']")" "Use this when the user wants a slide deck."
ck "nested key kept nested" "$(jget "$out" "['data']['frontmatterTree']['metadata']['author']")" "me"
ck "nested key not flattened" "$(jget "$out" "['data']['frontmatter'].get('author','')")" ""

echo "== 4. skill list filters =="
run "$SKILLM" skill new beta --desc "second skill"
ck "skill new rc" "$rc" 0
run "$SKILLM" group create 文档
ck "group create rc" "$rc" 0
run "$SKILLM" skill set-group beta 文档
ck "set-group rc" "$rc" 0
run "$SKILLM" skill disable beta
ck "disable rc" "$rc" 0
run "$SKILLM" skill list --group 文档
ck "filter by group" "$(jget "$out" "['data']['count']")" "1"
ck "filter keeps total" "$(jget "$out" "['data']['total']")" "2"
run "$SKILLM" skill list --group 未分组
ck "filter ungrouped" "$(jget "$out" "['data']['count']")" "1"
run "$SKILLM" skill list --state off
ck "filter state off" "$(jget "$out" "['data']['skills'][0]['id']")" "beta"
run "$SKILLM" skill list --q DECK
ck "filter query case-insensitive" "$(jget "$out" "['data']['count']")" "1"
run "$SKILLM" skill list --state sideways
ck "invalid --state rc" "$rc" 2

echo "== 5. dry-run =="
run "$SKILLM" skill new ghost --dry-run
ck "skill new --dry-run rc" "$rc" 0
ck "dry-run flag" "$(jget "$out" "['data']['dryRun']")" "True"
ck "dry-run exposes ops" "$(jget "$out" "['data']['ops'].__len__()")" "3"
if [ -d "$R/ghost" ]; then fail=$((fail + 1)); echo "  FAIL dry-run created the folder";
else pass=$((pass + 1)); echo "  ok   dry-run wrote nothing"; fi
mkdir -p "$ROOT/src/copy2" && printf -- '---\nname: copy2\ndescription: c\n---\n' > "$ROOT/src/copy2/SKILL.md"
run "$SKILLM" skill add "$(cygpath -m "$ROOT/src/copy2")" --dry-run
ck "skill add --dry-run rc" "$rc" 0
ck "dry-run has no planId" "$(jget "$out" "d.get('planId','')")" ""
if [ -d "$R/copy2" ]; then fail=$((fail + 1)); echo "  FAIL dry-run copied";
else pass=$((pass + 1)); echo "  ok   dry-run left no folder"; fi

echo "== 6. exit codes =="
run "$SKILLM" skill show nope
ck "not found rc" "$rc" 1
run "$SKILLM" skill add "$(cygpath -m "$ROOT/src/copy2")" --yes
ck "copy import rc" "$rc" 0
run "$SKILLM" skill add "$(cygpath -m "$ROOT/src/copy2")" --yes
ck "duplicate import rc (E_PRECHECK_FAILED)" "$rc" 3
run "$SKILLM" bind apply --plan deadbeef0000
ck "stale plan rc" "$rc" 3
run "$SKILLM" tool adapter show workbuddy
ck "adapter show rc" "$rc" 0
run "$SKILLM" tool adapter test workbuddy
ck "adapter test rc" "$rc" 0

echo "== 7. 参数守卫（apply 缺 --plan / verify 拼错工具 / git 预演）=="
for sub in "repo apply" "skill apply" "bind apply" "unbind apply" "batch apply" "recover apply" "checkpoint apply"; do
  run "$SKILLM" $sub
  ck "$sub without --plan rc" "$rc" 2
  ckc "$sub code is E_USAGE" "$out" "E_USAGE"
done
run "$SKILLM" bind apply --plan ""
ck "empty --plan rc" "$rc" 2
ckc "empty --plan code" "$out" "E_USAGE"
run "$SKILLM" bind apply --plan "../../meta"
ck "path traversal plan rc" "$rc" 2
ckc "traversal has no OS path" "$out" "invalid plan id"
run "$SKILLM" verify --tool workbudy
ck "verify unknown tool rc" "$rc" 1
ckc "verify unknown tool code" "$out" "E_UNSUPPORTED_TOOL"
run "$SKILLM" verify --tool workbuddy
ck "verify known tool rc" "$rc" 0

if command -v git >/dev/null 2>&1; then
  GITROOT="$ROOT/gitup"
  mkdir -p "$ROOT/gitplain"
  git init -q "$GITROOT" 2>/dev/null
  printf -- '---\nname: gitskill\ndescription: g\n---\n' > "$GITROOT/SKILL.md"
  ( cd "$GITROOT" && git add -A && git -c user.email=a@b -c user.name=t commit -qm init ) >/dev/null 2>&1
  run "$SKILLM" plan list
  before=$(jget "$out" "['data']['count']")
  run "$SKILLM" skill add "$(cygpath -m "$ROOT/gitplain")" --git --as g1
  ck "plain folder plan rc" "$rc" 1
  ckc "plain folder code is E_GIT_SOURCE" "$out" "E_GIT_SOURCE"
  run "$SKILLM" skill add "$(cygpath -m "$GITROOT")" --git --as g1 --ref no-such-branch
  ck "wrong ref plan rc" "$rc" 1
  ckc "wrong ref code is E_GIT_REF_NOT_FOUND" "$out" "E_GIT_REF_NOT_FOUND"
  run "$SKILLM" plan list
  ck "rejected git plans were not saved" "$(jget "$out" "['data']['count']")" "$before"
  run "$SKILLM" skill add "$(cygpath -m "$GITROOT")" --git --as gitskill
  ck "valid git plan rc" "$rc" 0
else
  echo "  skip git not available"
fi

echo "== 8. web shell parity =="
if command -v curl >/dev/null 2>&1; then
  ADDR=127.0.0.1:17399
  # 产物建在临时目录里，web/ 不在 exe 旁边，显式指过去（脚本中途 cd 过，相对的 ./web 也不可靠）
  SKILLM_UI_ADDR="$ADDR" SKILLM_CORE="$SKILLM" SKILLM_WEB="$REPO_ROOT/web" "$UI" >"$ROOT/ui.log" 2>&1 &
  UIPID=$!
  for _ in $(seq 1 40); do
    TOKEN=$(grep -o 'bearer token: .*' "$ROOT/ui.log" 2>/dev/null | awk '{print $3}')
    [ -n "${TOKEN:-}" ] && break
    sleep 0.25
  done
  post() { curl -s -o /dev/null -w '%{http_code}' -X POST "http://$ADDR/api/exec" \
    -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "$1"; }
  ck "web adapter show" "$(post '{"argv":["tool","adapter","show","workbuddy"]}')" "200"
  ck "web adapter test" "$(post '{"argv":["tool","adapter","test","workbuddy"]}')" "200"
  ck "web adapter delete still blocked" "$(post '{"argv":["tool","adapter","delete","workbuddy"]}')" "400"
  ck "web repo init --force still blocked" "$(post '{"argv":["repo","init","--path","D:/x","--force"]}')" "400"
  kill "$UIPID" 2>/dev/null
  wait "$UIPID" 2>/dev/null
else
  echo "  skip curl not available"
fi

echo "== 9. effective =="
run "$SKILLM" effective --tool workbudy
ck "effective unknown tool rc" "$rc" 1
ckc "effective unknown tool code" "$out" "E_UNSUPPORTED_TOOL"
# 一个自定义适配器 + 两个目录：readable 但是外部的、缺 SKILL.md 的。
# 断言只看三类计数，不断言 notLoaded 的条数——那取决于这台机器上仓库里有多少 skill。
TDIR="$ROOT/toolskills"
mkdir -p "$TDIR/foreign" "$TDIR/half"
printf -- '---\nname: foreign\ndescription: f\n---\n' > "$TDIR/foreign/SKILL.md"
cat > "$ROOT/e2etool.json" <<EOF
{"id":"e2etool","name":"E2E tool","version":1,
 "detect":{"dirs":["$(cygpath -m "$TDIR")"]},
 "link":{"preferred":"junction"},
 "skill":{"manifest":"SKILL.md","frontmatter":{"required":["name","description"],"nameMustMatchDir":true}},
 "disable":{"mode":"unlink"}}
EOF
run "$SKILLM" tool adapter save --file "$ROOT/e2etool.json"
ck "save ad hoc adapter rc" "$rc" 0
run "$SKILLM" effective --tool e2etool
ck "effective rc" "$rc" 0
ck "effective repoReady" "$(jget "$out" "['data']['repoReady']")" "True"
ck "effective foreign" "$(jget "$out" "['data']['tools'][0]['counts']['foreign']")" "1"
ck "effective broken" "$(jget "$out" "['data']['tools'][0]['counts']['broken']")" "1"
ckc "broken reason names the manifest" "$out" "SKILL.md"
run "$SKILLM" bind plan --skill deck --tool e2etool --yes
ck "bind to ad hoc adapter rc" "$rc" 0
run "$SKILLM" effective --tool e2etool
ck "effective after bind" "$(jget "$out" "['data']['tools'][0]['counts']['effective']")" "1"
ck "visible after bind" "$(jget "$out" "['data']['tools'][0]['counts']['visible']")" "3"
# 矩阵和生效视图必须说同一件事：一格是「生效」，一格是「未接入」，停用的那格不是待办。
run "$SKILLM" skill new gamma --desc "third skill"
ck "matrix fixture skill rc" "$rc" 0
run "$SKILLM" matrix
ck "matrix rc" "$rc" 0
read -r mxdcell mxgcell mxbcell mxcols <<<"$(printf '%s' "$out" | python -c "
import json,sys
d=json.load(sys.stdin)['data']
cols=[t['id'] for t in d['tools']]
i=cols.index('e2etool')
def cell(s):
    for r in d['rows']:
        if r['skill']==s: return r['cells'][i]
    return 'NONE'
print(cell('deck'), cell('gamma'), cell('beta'), len(cols))" 2>/dev/null)"
ck "matrix cell for bound skill" "$mxdcell" "effective"
ck "matrix cell for unbound skill" "$mxgcell" "missing"
ck "matrix cell for disabled skill" "$mxbcell" "disabled"
# 内置适配器永远在：列数不能退化成「只有一个工具」。
ck "matrix keeps every adapter as a column" "$(test "${mxcols:-0}" -ge 4 && echo yes || echo "$mxcols")" "yes"
run "$SKILLM" unbind plan --skill deck --tool e2etool --yes
ck "unbind from ad hoc adapter rc" "$rc" 0

echo "== 10. 收编（并入 + 就地接回）=="
# 源就在工具目录里：move 之后必须就地建回投影，否则「并入」的字面结果就是那个
# 工具立刻读不到它——v0.3「接入时逐条决定」的一半就在这条上。
# 上一段最后把 deck 断开了；先接回来，它既是「工具目录里的链接」样本，
# 也让后面的「会加载」计数有两只（deck + adoptme）。
run "$SKILLM" bind plan --skill deck --tool e2etool --yes
ck "re-bind deck for adopt fixtures rc" "$rc" 0
mkdir -p "$TDIR/adoptme"
printf -- '---\nname: adoptme\ndescription: parked in a tool dir\n---\n' > "$TDIR/adoptme/SKILL.md"
printf 'extra\n' > "$TDIR/adoptme/extra.md"
# 仓库已有同名、内容不同：扫描要给逐文件差异，而不是一个「已在仓库」标签。
mkdir -p "$TDIR/gamma"
printf -- '---\nname: gamma\ndescription: tool version\n---\n' > "$TDIR/gamma/SKILL.md"
printf 'only in tool\n' > "$TDIR/gamma/tool-only.md"
run "$SKILLM" tool scan --tool e2etool --json
ck "tool scan rc" "$rc" 0
read -r sc_in sc_add sc_rem sc_chg sc_files <<<"$(printf '%s' "$out" | python -c "
import json,sys
items={i['name']:i for i in json.load(sys.stdin)['data']['items']}
g=items.get('gamma',{})
d=g.get('diff') or {}
print(int(bool(g.get('inRepo'))), d.get('added',-1), d.get('removed',-1), d.get('changed',-1), len(d.get('files',[])))" 2>/dev/null)"
ck "scan marks the same-name skill" "$sc_in" 1
ck "scan counts the tool-only file as added" "$sc_add" 1
ck "scan counts the changed manifest" "$sc_chg" 1
ck "scan lists diff samples" "$([ "${sc_files:-0}" -ge 2 ] && echo yes || echo "$sc_files")" "yes"
run "$SKILLM" skill add "$TDIR/adoptme" --move --as adoptme
ck "adopt preview rc" "$rc" 0
ckc "adopt preview promises 接回" "$out" "接回"
run "$SKILLM" skill add "$TDIR/adoptme" --move --as adoptme --yes
ck "adopt apply rc" "$rc" 0
ck "adopt reports linked" "$(jget "$out" "['data']['linked']")" "True"
run "$SKILLM" effective --tool e2etool --json
ck "adopt keeps the tool loading it" "$(jget "$out" "['data']['tools'][0]['counts']['effective']")" "2"
read -r ac_kind ac_managed <<<"$(printf '%s' "$out" | python -c "
import json,sys
e=json.load(sys.stdin)['data']['tools'][0]['entries']
row=[x for x in e if x['skill']=='adoptme']
print(row[0]['kind'], int(row[0]['managed'])) if row else print('NONE',-1)" 2>/dev/null)"
ck "adopted slot is a managed link" "$ac_kind" "link"
ck "adopted slot is owned by the ledger" "$ac_managed" 1
# 同名收编是替换：工具目录里那份接管，旧版整份进备份，并且留下检查点。
run "$SKILLM" skill add "$TDIR/gamma" --move --as gamma --replace --yes
ck "replace same-name rc" "$rc" 0
ckc "replace says where the old copy went" "$out" "replaced-gamma"
ck "repo now holds the tool version" "$(grep -c 'tool version' "$R/gamma/SKILL.md" 2>/dev/null)" "1"
run "$SKILLM" effective --tool e2etool --json
ck "replace links the skill back" "$(jget "$out" "['data']['tools'][0]['counts']['effective']")" "3"
run "$SKILLM" checkpoint list --json
ckc "replace leaves a checkpoint" "$out" "替换仓库里的 gamma"
# 链接不能当收编源：移动它等于把链接搬进仓库，而不是内容。
run "$SKILLM" skill add "$TDIR/deck" --move --as deck2 --yes
ck "junction source refused rc" "$([ "$rc" -ne 0 ] && echo yes || echo no)" "yes"
ckc "refusal says 链接" "$out" "链接"
if [ -d "$R/deck" ]; then pass=$((pass + 1)); echo "  ok   refused adopt left the repo alone";
else fail=$((fail + 1)); echo "  FAIL refused adopt touched the repo"; fi

echo
echo "passed: $pass  failed: $fail"
cd /d/project/skillManager 2>/dev/null || cd /
rm -rf "$ROOT" 2>/dev/null
[ "$fail" -eq 0 ]
