# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

Backlog TUIは、Backlog（プロジェクト管理ツール）の課題をターミナル上で閲覧するためのGoアプリケーション。

## Build & Run

```bash
go build -o backlog-tui .
./backlog-tui                           # プロファイル選択から開始
./backlog-tui --profile myprofile       # プロファイル指定で直接起動
./backlog-tui --profile myprofile --open PROJECT-123  # 課題を直接表示
```

## Architecture

Bubble Tea（Elm Architecture）ベースのTUIアプリケーション。

- `main.go` — エントリポイント。CLIフラグ解析、credentials読み込み、Bubble Tea Program起動
- `internal/ui/app.go` — UIの全状態管理。`App`構造体が`tea.Model`を実装し、viewStateで画面遷移を管理（プロファイル選択→プロジェクト一覧→課題一覧→課題詳細→添付ファイル/画像プレビュー）
- `internal/config/credentials.go` — `~/.backlog/credentials`（INI形式: `[profile名]`, `base_url=`, `api_key=`）の読み込み
- `internal/api/client.go` — コメント取得用の独自APIクライアント。backlogライブラリ（`kenzo0107/backlog`）がコメント添付ファイル情報（changeLog内のattachmentInfo）を取得できないため、直接REST APIを呼び出している

## Key Dependencies

- `github.com/charmbracelet/bubbletea` — TUIフレームワーク
- `github.com/charmbracelet/bubbles` — list, viewport, spinner, textinputコンポーネント
- `github.com/charmbracelet/lipgloss` — スタイリング
- `charm.land/glamour/v2` — Markdownレンダリング（課題説明・コメント表示）
- `github.com/kenzo0107/backlog` — Backlog API Goクライアント（ポインタベースのフィールドを多用: `*string`, `*int`等）
- `github.com/blacktop/go-termimg` — ターミナル内画像プレビュー

## Important Patterns

- backlogライブラリのモデルフィールドはすべてポインタ型。`deref()`ヘルパーで`*string`をsafeにデリファレンスしている
- `api.Client`は`kenzo0107/backlog`クライアントとは別物。コメント添付ファイル取得のために独自実装
- 非同期データ取得はBubble Teaの`tea.Cmd`パターンで実装（`fetchXxx()` → `xxxLoadedMsg`）
- 課題一覧はページネーション対応（100件ずつ、最終ページ到達時に自動追加読み込み）
