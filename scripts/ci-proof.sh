#!/usr/bin/env bash
# ci-proof.sh <owner/repo> <sha> — bu commit'in main'e push'uyla koşan CI
# (ci.yml) bütünüyle yeşil mi? stdout: `proven=true` ya da `proven=false`
# ($GITHUB_OUTPUT biçimi); açıklama stderr'e. release.yml kapısı `true`
# görürse go vet + go test'i yinelemez. Şüphede her zaman `false`: hata,
# eksik yetki ya da bitmemiş koşu testlerin koşmasıyla sonuçlanır. PR koşuları
# sayılmaz (event=push, branch=main): birleşmiş kodu sınamamış olabilirler.
set -uo pipefail
repo="${1:-}" sha="${2:-}" n=""
if [[ -n "$repo" && "$sha" =~ ^[0-9a-f]{40}$ ]]; then
  n="$(gh api "repos/$repo/actions/workflows/ci.yml/runs?head_sha=$sha&event=push&branch=main&status=completed&per_page=20" \
    -q "[.workflow_runs[] | select(.head_sha==\"$sha\" and .event==\"push\" and .head_branch==\"main\")] | sort_by(.created_at) | last | .conclusion")" || n=""
fi
if [[ "$n" == "success" ]]; then
  echo "ci-proof: $sha main'de CI'dan geçti" >&2
  echo "proven=true"
else
  echo "ci-proof: kanıt yok (sonuç: ${n:-okunamadı}), testler burada koşacak" >&2
  echo "proven=false"
fi
