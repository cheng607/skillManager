#!/usr/bin/env bash
# Isolated end-to-end check for the five fixes. Never touches the real repo:
# everything lives under a temp dir with LOCALAPPDATA redirected there.
set -uo pipefail
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
T=$(mktemp -d)
# 被测 CLI 建在临时目录里，跑完不需要留着；bin/ 只保留发行用的 SkillM.exe。
BIN=${BIN:-$T/bin/cli/skillm.exe}
if [ ! -x "$BIN" ]; then
  echo "  building cli into ${BIN%/cli/skillm.exe} ..."
  OUT="${BIN%/cli/skillm.exe}" bash "$REPO_ROOT/build.sh" cli >/dev/null || exit 1
fi
export LOCALAPPDATA="$T/la"
mkdir -p "$T/la"
R="$T/repo"
pass=0; fail=0
ck() { if [ "$1" = "$2" ]; then echo "  ok   $3"; pass=$((pass+1)); else echo "  FAIL $3 (got '$1' want '$2')"; fail=$((fail+1)); fi; }
pid() { python -c "import sys,json;d=json.load(sys.stdin);print(d.get('planId') or '')"; }

"$BIN" repo init --path "$R" >/dev/null 2>&1

# ---------- 1. skill add --git --ref ----------
G="$T/git-src"; mkdir -p "$G"
git -C "$G" init -q -b main
printf -- '---\nname: gitskill\ndescription: from git\n---\n# main version\n' > "$G/SKILL.md"
git -C "$G" add -A >/dev/null
git -C "$G" -c user.email=a@b -c user.name=a commit -qm main
git -C "$G" checkout -q -b feature
printf 'feature-only\n' > "$G/FEATURE_MARKER.txt"
git -C "$G" add -A >/dev/null
git -C "$G" -c user.email=a@b -c user.name=a commit -qm feature
git -C "$G" checkout -q main

GU=$(cygpath -m "$G")
OUT=$("$BIN" skill add "$GU" --git --ref feature --as gitskill 2>/dev/null)
PLAN=$(echo "$OUT" | pid)
echo "1) git --ref"
echo "$OUT" | python -c "import sys,json;d=json.load(sys.stdin);print('  预演 note:',d['data']['ops'][0]['note'])"
"$BIN" skill apply --plan "$PLAN" >/dev/null 2>&1
ck "$(git -C "$R/gitskill" rev-parse --abbrev-ref HEAD)" "feature" "克隆到了 feature 分支"
ck "$(test -f "$R/gitskill/FEATURE_MARKER.txt" && echo yes || echo no)" "yes" "feature 分支的文件存在"
UP=$("$BIN" skill upstream gitskill 2>/dev/null)
echo "$UP" | python -c "import sys,json;d=json.load(sys.stdin)['data'];print('  upstream:',d['status'],'localRef=',d['localRef'],'refMismatch=',d['refMismatch'])"
ck "$(echo "$UP" | python -c "import sys,json;print(json.load(sys.stdin)['data']['status'])")" "up-to-date" "upstream 不再误报"

# ---------- 2. 文件夹复制导入 ----------
mkdir -p "$T/copyone"
printf -- '---\nname: copyone\ndescription: copied\n---\n# copy\n' > "$T/copyone/SKILL.md"
OUT=$("$BIN" skill add "$(cygpath -m "$T/copyone")" 2>/dev/null)
PLAN=$(echo "$OUT" | pid)
echo "2) 文件夹导入"
echo "$OUT" | python -c "import sys,json;d=json.load(sys.stdin);print('  预演 op:',d['data']['ops'][0]['op'],'/',d['data']['summary'])"
"$BIN" skill apply --plan "$PLAN" >/dev/null 2>&1
ck "$(test -f "$T/copyone/SKILL.md" && echo kept || echo gone)" "kept" "复制模式保留源目录"
ck "$(test -f "$R/copyone/SKILL.md" && echo yes || echo no)" "yes" "仓库里有副本"

# ---------- 3. 停用 / 启用重建投影 ----------
T1="$T/toolskills"; mkdir -p "$T1"
mkdir -p "$T/la/skillm/adapters"
python - "$T/la/skillm/adapters/t1.json" "$(cygpath -m "$T1")" <<'PY'
import json,sys
p,dirs=sys.argv[1],sys.argv[2]
json.dump({"id":"t1","name":"T1","version":1,
 "detect":{"dirs":[dirs],"resolve":"realpath","marker":"SKILL.md"},
 "skillsDir":"","link":{"preferred":"junction","fallback":[],"entryKind":"dir","atomic":True},
 "skill":{"manifest":"SKILL.md","frontmatter":{"required":["name","description"],"optional":[],"nameMustMatchDir":True},"ignore":[]},
 "verify":{"readBack":True,"requireParsableFrontmatter":True},"disable":{"mode":"unlink"}},
 open(p,'w',encoding='utf-8'))
PY
echo "3) 停用 / 启用"
PLAN=$("$BIN" bind plan --skill copyone --tool t1 2>/dev/null | pid)
"$BIN" bind apply --plan "$PLAN" >/dev/null 2>&1
ck "$(test -e "$T1/copyone" && echo linked || echo none)" "linked" "初始接入成功"
"$BIN" skill disable copyone >/dev/null 2>&1
ck "$(test -e "$T1/copyone" && echo linked || echo none)" "none" "停用后投影消失"
"$BIN" skill enable copyone >/dev/null 2>&1
ck "$(test -e "$T1/copyone" && echo linked || echo none)" "linked" "启用后投影重建"
ck "$("$BIN" verify 2>/dev/null | python -c "import sys,json;d=json.load(sys.stdin)['data'];print(d['ok'],d['bad'])")" "1 0" "verify 报告链接健康"

# ---------- 4. doctor 三类体检项 ----------
mkdir -p "$R/orphan"; printf -- '---\nname: orphan\ndescription: o\n---\n' > "$R/orphan/SKILL.md"
mkdir -p "$R/badfm"; printf 'no frontmatter\n' > "$R/badfm/SKILL.md"
mkdir -p "$T1/foreign"
python - "$R/.skillm/meta.json" <<'PY'
import json,sys
p=sys.argv[1]; m=json.load(open(p,encoding='utf-8'))
m['skills']['ghost']={"group":None,"tags":[],"enabled":True,"source":{"type":"import","at":"2026-01-01"},"addedAt":"2026-01-01"}
m['skills']['badfm']={"group":None,"tags":[],"enabled":True,"source":{"type":"import","at":"2026-01-01"},"addedAt":"2026-01-01"}
json.dump(m,open(p,'w',encoding='utf-8'),ensure_ascii=False,indent=2)
PY
echo "4) doctor"
DOC=$("$BIN" doctor 2>/dev/null)
echo "$DOC" | python -c "
import sys,json
d=json.load(sys.stdin)['data']
codes={c['code'] for c in d['checks']}
print('  warnings:')
for w in d['warnings']: print('    -',w['code'],'|',w['msg'])
print('  issues =',d['issues'])
for want in ['W_META_GHOST','W_ORPHAN_DIR','W_FRONTMATTER','W_FOREIGN_ENTRY']:
    print('  ','ok  ' if want in codes else 'FAIL','报告了',want)
"
ck "$(echo "$DOC" | python -c "import sys,json;d=json.load(sys.stdin)['data'];c={x['code'] for x in d['checks']};print(all(w in c for w in ['W_META_GHOST','W_ORPHAN_DIR','W_FRONTMATTER','W_FOREIGN_ENTRY']))")" "True" "四类体检项齐全"

# ---------- 5. bind 预演占用预检 ----------
mkdir -p "$T1/gitskill"; printf 'user data\n' > "$T1/gitskill/keep.txt"
echo "5) bind 占用预检"
BIND=$("$BIN" bind plan --skill gitskill --tool t1 2>/dev/null); RC=$?
echo "$BIND" | python -c "import sys,json;d=json.load(sys.stdin);e=d.get('error') or {};print('  code:',e.get('code'),'| msg:',e.get('msg'),'| hint:',e.get('hint'))" 2>/dev/null
ck "$(echo "$BIND" | python -c "import sys,json;print((json.load(sys.stdin).get('error') or {}).get('code','none'))")" "E_PRECHECK_FAILED" "预演阶段就拒绝占用"
ck "$(cat "$T1/gitskill/keep.txt")" "user data" "占用者内容未被改动"

echo
echo "全部 $pass 通过 / $fail 失败  (临时目录 $T)"
