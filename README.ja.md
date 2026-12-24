# MyGoTracer

[한국어](README.md) | **日本語**

> ※ 本ドキュメントは韓国語版（[README.md](README.md)）をもとに翻訳したものです。

[MyGo](https://github.com/kkssss123/mygo) サーバーが出力した JSONL ログを事後解析するシングルバイナリ CLI です。ログを見やすく整形して出力し、条件ごとにフィルタリングを行い、運用サマリーレポートと終了コードを返します。外部依存を最小限に抑え、Go 標準ライブラリを中心に実装しました。

## 運用フローアーキテクチャ

```text
MyGo Server
    │
    │ JSONL Logs
    ▼
MyGoTracer
    │
    ├── Log Filtering
    ├── Incident Analysis
    └── Usage Summary
             │
             ▼
         Exit Code
             │
             ▼
    External Script / Cron
             │
             ▼
     Discord Webhook
```

MyGo サーバーが出力した JSONL ログを MyGoTracer が読み込み、フィルタリング・分析を行って、サマリーレポートと終了コードを返します。通知は、終了コードを確認する外部スクリプト（cron）が Discord Webhook で送信します。

<details>
  <summary>実行例</summary>
  <br>

  <img width="1094" height="491" alt="image" src="https://github.com/user-attachments/assets/4d02004a-d8ce-4705-8fc9-2d2a0d0a2c02" />
  <br>
  - 通常のログ閲覧およびフィルタリング出力例
  <br><br>

  <img width="1030" height="748" alt="image (1)" src="https://github.com/user-attachments/assets/0cd5d33a-4b97-4f9d-82ba-9cb29019c71e" />
  <br>
  - OCI cron を活用した Discord Webhook 出力例（<code>--summary</code>）
</details>

## プロジェクトの背景

`MyGo` はリクエストログをコンソールとファイルに記録しますが、保存したログを後から確認したり、運用状態を把握したりするツールがありませんでした。MyGoTracer はその役割だけを担います。リアルタイム出力は行わず、保存されたログを 1 行ずつ読み込んで分析します。Go のインターフェース、エラー処理、ストリーミング I/O、JSON デシリアライズを段階的に学ぶ目的もあります。

**設計原則**

- ステートレスな単一 CLI です。DB や常駐プロセスを持たず、入力を読んで結果を出力したら終了します。
- 標準入出力、ローカルファイル、終了コードだけを使います。ネットワーク通信や webhook 呼び出しは行いません。
- ログを 1 行ずつ処理するため、大きなファイルでも全体をメモリに載せません。
- 定期実行、重複実行の防止、通知の送信は呼び出し側（cron、スクリプト）が担当します。
- 訪問者は元の IP ではなく、ソルト付き HMAC-SHA256 ハッシュだけで区別します。

## バージョン履歴

| バージョン | 内容 |
|---|---|
| v0.1 | ストリーミングパーサー、ターミナル出力（カラー）、不正行のサマリー |
| v0.2 | レベル・ステータスコード・パス・エラー・遅延時間のフィルター |
| v0.3 | 運用サマリー（`--summary`）、`--since`、新規訪問者の検出（`--seen-file`）、終了コード `3`・`4` |

## クイックスタート

Go 1.26 以上が必要です。

```bash
git clone https://github.com/kkssss123/mygotracer.git
cd mygotracer
go build -o mygotracer ./cmd/mygotracer
```

```bash
# ファイルを読む
./mygotracer mygo.log

# 標準入力
cat mygo.log | ./mygotracer -

# ステータス 500 のうち遅い（500ms 以上）リクエストだけ
./mygotracer --status 500 --slow 500 mygo.log

# 運用サマリー
MYGOTRACER_IP_SALT=secret ./mygotracer --summary mygo.log
```

## 使い方

```text
mygotracer [OPTIONS] <INPUT>
```

`<INPUT>` はログファイル 1 つ、または `-`（標準入力）です。オプションは入力の前に置き、それぞれ 1 回だけ指定できます。

| オプション | 説明 |
|---|---|
| `--level <LEVEL>` | 指定したレベル以上だけを含めます（`INFO` < `WARN` < `ERROR`、大文字小文字は区別しません）。 |
| `--status <CODE>` | ステータスコード（100–599）が完全一致する HTTP リクエストだけを含めます。 |
| `--path <KEYWORD>` | パーセントデコード後の `path`（クエリを含む）に検索語が含まれるログだけを含めます。NFC 正規化を適用し、大文字・小文字を区別しません。 |
| `--errors-only` | `error` フィールドを持つレコードだけを含めます。空文字列でも含めます。 |
| `--slow <MS>` | `duration_ms` が閾値以上の HTTP リクエストだけを含めます。 |
| `--since <RFC3339>` | 指定時刻以降（境界を含む）のレコードだけを含めます。 |
| `--summary` | ログ行の代わりに運用サマリーレポートを出力します。 |
| `--seen-file <PATH>` | 新規の正常セッションを記録する状態ファイルです（`--summary` が必要）。 |
| `-h`, `--help` | 使い方を表示して終了します。 |

フィルターを複数指定した場合は、すべてを満たすログだけを出力します（AND）。一致するログがなくても、入力にエラーがなければ終了コードは `0` です。

## 入力ログの形式

1 行に JSON オブジェクト 1 つの JSONL で、MyGo v2.0 のログ仕様に従います。

- **共通フィールド（必須）:** `time`（RFC3339）、`level`（`INFO`・`WARN`・`ERROR`）、`msg`
- **HTTP リクエストログ:** `msg` がちょうど `"http request"` のログです。`method`、`path`、`status`（100–599）が必須で、`duration_ms`、`remote`、`error` は任意です。
- **システムイベントログ:** それ以外のすべてのログです。`method` や `path` などを含んでいても、システムイベントとして分類します。
- **未知のフィールド**は無視します。
- **不正な行**（JSON 構文エラー、スキーマエラー）はスキップして処理を続けます。終了時に stderr へ種類別の件数、最初の 20 行の行番号、省略した件数を出力し、終了コード `1` を返します。空行は無視し、空の入力は 0 件の成功として扱います。

## 運用サマリー（`--summary`）

```bash
mygotracer --summary [FILTER OPTIONS] [--since <RFC3339>] [--seen-file <PATH>] <INPUT>
```

個々のログ行は出力せず、人が読めるレポートだけを stdout に出力します。入力品質の指標（総行数、有効レコード数、不正行数）とサーバーのセッション状態は、フィルターや `--since` に関係なく入力全体が対象です。

### サーバー状態と障害トリアージ

- `Server started` / `Server stopped successfully` のペアでセッション状態を判定します。

  | 状態 | 条件 |
  |---|---|
  | 正常終了 | start の後に正常な stop がある |
  | 異常な再起動 | stop がないまま新しい start が現れる |
  | 実行中 | EOF まで stop がない（`running; liveness not guaranteed`） |
  | `unknown` | start マーカーがない、またはログのローテーションで境界が分からない（情報表示のみで、単独では exit `3` にしない） |

- 次をインシデントとして集計します。
  - `panic recovered` イベント
  - すべての `5xx` レスポンス
  - `error` フィールドを持つ `2xx` レスポンス（ストリーミング・レスポンスの異常）
  - 異常な再起動の原因となった `Server started`
- `2xx + error` のメッセージに `context canceled`、`broken pipe`、`connection reset by peer`、`connection was aborted`、`forcibly closed by the remote host` が含まれる場合は、クライアントによる切断として分離します。参考件数だけを表示し、exit `3` の対象から外します。`5xx` にはこの例外を適用しません。
- 種類別の総件数を表示し、詳細は新しい順に最新 10 件だけを表示します。パスはクエリを除いた pathname、エラーメッセージは 1 行で最大 120 文字です。

### 訪問者ファネル

IP ベースの pseudonymous client key ごとに、各ステップへの到達数を個別に数えます。順序は強制せず、実際の訪問者数ではなく推定値です（NAT、IP の変更、proxy の影響があります）。

| ステップ | 条件（いずれも `error` フィールドなし） |
|---|---|
| 公開ページへのアクセス | `GET /` → 2xx または 304 |
| ログイン成功 | `POST /api/login` → 204 |
| ディレクトリ閲覧 | `GET /api/entries`、`q` がない、または空 → 2xx |
| ファイル検索 | `GET /api/entries`、`q` が空でない → 2xx |
| ファイル/メディア閲覧 | `GET /api/files` → 2xx または 304 |
| ZIP ダウンロード | `POST /api/download-zip` → 2xx |

成功した ZIP リクエストの `paths` から、人気パスの Top 5 を集計します。

### ノイズの分離

- `404` レスポンスは、サーバー障害ではなく参考件数としてだけ数えます。ログだけではボットのスキャンと通常の欠落を区別できないため、scanner とは断定しません。
- `POST /api/login` の `401` は、ログイン失敗の試行回数としてだけ数えます。
- `http: TLS handshake error` で始まるイベントは、`TLS handshake errors` という 1 つのカウンターとしてだけ数えます。アドレスなどの詳細は出力しません。

### 新規の正常セッション検出

`--seen-file` を指定すると、初めて見るクライアントの正常なセッションを検出します。

- 候補は、成功した `POST /api/login`（204）と、成功した保護 API（`/api/entries`、`/api/files`、`/api/download-zip`）のリクエストです。
- クライアントは `remote` フィールドの IP を正規化し、`HMAC-SHA256(MYGOTRACER_IP_SALT)` でハッシュ化して識別します。元の IP とハッシュはレポートに出力しません。解釈できない `remote` は、識別不能の件数としてだけ数えます。
- 状態ファイルには、小文字 64 桁の hex ハッシュを 1 行に 1 つ保存します。存在しなければ自動作成し、権限は `0600` です。一時ファイルに書き込んでから atomic rename で置き換えます。
- `--seen-file` がない場合は、ファネルのユニーク数だけを計算し、新規検出と exit `4` は無効になります。

### 環境変数

| 環境変数 | 必須 | 説明 |
|---|---|---|
| `MYGOTRACER_IP_SALT` | `--summary` 時は必須 | IP ハッシュ用のソルトです。未設定または空の場合は exit `1` です。 |
| `MYGOTRACER_OPERATOR_IPS` | 任意 | カンマ区切りの運用者 IP 一覧です。同じ方法でハッシュ化して比較します。形式が不正な場合は exit `1` です。 |

## 終了コード

| コード | 意味 |
|---|---|
| `0` | 正常 |
| `1` | 実行時・I/O・パース・設定のエラー（不正な行を含む） |
| `2` | CLI の使い方・フラグのエラー |
| `3` | フィルター範囲内のサーバー障害または異常な再起動 |
| `4` | `--seen-file` 使用時に新規の正常セッションを登録 |

複数の条件が重なった場合は、レポートにはすべて表示し、優先度が最も高いコード 1 つだけを返します。優先順位は `2 > 1 > 3 > 4 > 0` です。

## 運用例

監視用サーバーで cron がログを収集し、`mygotracer --summary` を実行します。終了コードに応じて、スクリプトが通知を送ります。`mygotracer` は webhook の URL や認証情報を受け取りません。

| 終了コード | スクリプトの動作 |
|---|---|
| `0` | 通知なし |
| `1`, `2` | 設定・実行エラーの通知 |
| `3` | サーバー障害の通知 |
| `4` | 新規の正常セッションの通知 |

- `flock` で cron の重複実行を防ぎます。
- ソルトは固定し、3 日周期で `seen-file` だけを削除して初期化します。
- プロセスの死活監視と再起動は、外部の liveness probe や systemd が担当します。ログ上のセッション状態だけでは、生存を保証できません。
- 実際のクライアント IP を `remote` に正しく記録するのは、MyGo サーバーと proxy 設定の責任です。MyGoTracer は `X-Forwarded-For` を再解釈しません。

## 構成

```text
cmd/mygotracer/        エントリーポイント、フラグ処理、終了コード
internal/logparse/     JSONL のストリーミング読み込み、パース、フィルター
internal/summary/      集計、IP ハッシュ、seen-file、レポート出力
testdata/              サンプルログ
```

- **標準ライブラリ:** `bufio`（ストリーミング読み込み）、`encoding/json`、`crypto/hmac`、`net/netip`、`flag`、`net/url`、`time`
- **外部モジュール:** `golang.org/x/term`（TTY 判定によるカラー制御）、`golang.org/x/text`（Unicode 正規化と case-fold）

## テスト

```bash
go test ./...
go test -race ./...
```

> 開発の過程、OCI での実運用プロセスおよびトラブルシューティングの記録は [Notion の開発記録（韓国語）](https://app.notion.com/p/story2701/MyGoTracer-42d500aa63c8804cb33fd6ed31068a7a?source=copy_link) にまとめています。