# loveblood

[![CI](https://github.com/k-tkym/loveblood/actions/workflows/ci.yml/badge.svg)](https://github.com/k-tkym/loveblood/actions/workflows/ci.yml)

日本赤十字社 献血Web会員サービス「ラブラッド」(https://www.kenketsu.jp/)
の非公式Goクライアント。献血記録（血圧・脈拍、生化学検査7項目、
血球計数検査8項目）の**全履歴**を一度に取得する。

公式サイトは一度に3回分しか比較表示できない。「過去全部の遷移を見たい」
という元記事（PHP版
https://qiita.com/rana_kualu/items/38df213f5e30326a81a8 ）への
オマージュとして、3回分ずつ遡って全件を集めるGo版を書いた。

![-format html の出力例（ダミーデータ）](docs/chart.png)

## 特徴

- **全履歴取得** — 初回献血から最新まで、検査結果のある全回分
- **依存ゼロ** — 標準ライブラリのみ（`net/http` + 正規表現）
- **壊れにくい** — フォームのフィールド名（`Login:j_id78:j_id80` のような
  VisualforceのコンポーネントID）はハードコードせず、ページから動的に発見する。
  実際、元記事当時の `j_id38` は現在の `j_id78` に変わっている
- **型付き** — 値は `*float64`（未測定は `nil`）で返る
- **行儀よく** — リクエスト間に遅延を入れ、User-Agentで名乗る

## インストール

```sh
go get github.com/k-tkym/loveblood
```

## 使い方（ライブラリ）

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/k-tkym/loveblood"
)

func main() {
	ctx := context.Background()
	client := loveblood.NewClient()

	// 献血者コード（献血カード記載の10桁）とパスワード
	if err := client.Login(ctx, "1234567890", "password"); err != nil {
		log.Fatal(err)
	}
	// 献血記録確認用パスワード（ログインパスワードとは別）
	if err := client.LoginRecord(ctx, "1234"); err != nil {
		log.Fatal(err)
	}

	records, err := client.Records(ctx) // 全履歴、古い順
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range records {
		// 未測定の項目は nil なので、参照前にチェックする
		if r.ALT != nil && r.Hemoglobin != nil {
			fmt.Printf("%s ALT=%v Hb=%v\n", r.Date, *r.ALT, *r.Hemoglobin)
		}
	}
}
```

取得できる項目は `Record` 構造体を参照。血圧（最高/最低）・脈拍、
ALT・γ-GTP・総蛋白・アルブミン・A/G比・コレステロール・グリコアルブミン、
赤血球数・ヘモグロビン量・ヘマトクリット値・MCV・MCH・MCHC・白血球数・
血小板数の計18項目。

## 使い方（CLI）

認証情報は環境変数でのみ受け取る（フラグや引数には置かない。
シェル履歴やプロセス一覧に残さないため）。

```sh
export KENKETSU_CODE=1234567890
read -s KENKETSU_PASSWORD; export KENKETSU_PASSWORD
read -s KENKETSU_RECORD_PASSWORD; export KENKETSU_RECORD_PASSWORD

go run github.com/k-tkym/loveblood/cmd/kenketsu@latest > kenketsu.csv
go run github.com/k-tkym/loveblood/cmd/kenketsu@latest -format json
go run github.com/k-tkym/loveblood/cmd/kenketsu@latest -format html > kenketsu.html
```

`-format html` は全18項目の推移グラフ（基準値の帯付き）を1枚の
HTMLファイルとして出す。JavaScriptなし・外部リソースなしの
自己完結ファイルなので、ブラウザで開くだけでよい。
過去に書き出したCSVから描く場合はログイン不要で
`-input kenketsu.csv -format html`。
基準値の帯は男性基準がデフォルトで、赤血球数・ヘモグロビン量・
ヘマトクリット値については `-sex female` で女性基準に切り替えられる。

出力例（CSV）:

```csv
date,pressure_max,pressure_min,pulse,alt,gamma_gtp,...
2026/10/14,128,82,68,24,31,...
```

## 仕組み

ラブラッドはSalesforce Visualforceで構築されているため、APIではなく
フォーム送信の再現でログインする。

1. ログインページを取得し、ViewState等のhiddenフィールドと
   フォームのフィールド名を発見する
2. 献血者コードとパスワードをPOSTし、返ってくる `frontdoor.jsp`
   へのリダイレクトを一度踏んでセッションを確立する
3. 献血記録確認用パスワードで二段目の認証を通す
4. 記録ページのスライダーから全記録IDを集め、3回分ずつ遡って
   検査結果テーブルをパースする

## 注意

- 非公式クライアント。日本赤十字社とは無関係で、公式の承認も受けていない。
  「ラブラッド」は日本赤十字社のサービス名。
- 自分のアカウントの自分の記録を取得する用途を想定。他人の認証情報での
  利用や、取得した検査結果の公開は想定していない。
- サーバーに負荷をかけないよう、リクエスト間に遅延を入れている。
  頻繁な実行や並列実行はしないこと。
- 検査結果は献血後5日程度でWebに反映される。
- サイト側の仕様変更で壊れる可能性がある。その場合は
  `testdata/` のフィクスチャを実際のページに合わせて更新する。
- 認証情報や取得したCSV/JSONをリポジトリにコミットしないこと
  （`.gitignore` で除外済み）。
- 献血時の検査結果は健康診断の代替にはならない。気になる数値は
  医療機関に相談を。

## ライセンス

MIT License（[LICENSE](LICENSE)）
