package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

const usage = `jrp - Language Review Planner

Usage:
  jrp --lang <ja|en|fr> <command> [options]

Commands:
  import       Import archive content from stdin to COS (initial migration)
  add-words    Add new words to the archive
  gen-plan     Generate today's review Excel plan
  export-hard  Export ALL hard words (钉子户) to a standalone Excel (read-only; --register to register the plan)
  record       Record review results and update archive
  update-def   Update a word's definition
  update-word  Update a word's target-language form (fix typos)
  stats           Show statistics for the last N days
  dedupe          Remove duplicate word entries from the archive
  merge-words     Merge two entries that are the same word under different forms
  save-lesson     Save a knowledge document to COS
  list-knowledge  List all knowledge documents in COS
  get-knowledge   Download a knowledge document from COS
  word-meta       Upload/inspect the word part-of-speech table (词汇总表用词性)
  word-note       Set/clear/list per-word notes (备注：近义词怎么区分)
  encrypt-env     Encrypt the plaintext .env into .env.enc (AES-256-GCM)
  decrypt-env     Decrypt .env.enc back to plaintext .env (for credential migration)
  serve           Start the web review UI (keyboard + handwriting input)
  sentence-migrate  Read-only precheck of sentence_history/sentence_wrong
  sentence-lint    Read-only check that every bank sentence is real textbook text
  sentence-bank    Sentence bank management (--file upload / --dump / --stats)
  sentence-preview  Read-only dry run: which sentences would be picked today
  judge-prompt       View / upload / reset the LLM prompt template for 造句 judgement
  refine-prompt      View / upload / reset the LLM prompt template for 字幕精校
  refine-config      View / set / reset 字幕精校旋钮（按题目切分 / 超时 / 模型）
  sentence-review-todo  List words that qualify for 回炉 but have no transformed sentence yet
  sentence-review-stats  Read-only: 回炉变形句库覆盖多少词/多少课、平均句长（难度代理）
  sentence-review-weak   Read-only: 列出「上次错/待测试」但还没有变形句的词 + 原型句骨架 (--limit / --protos)
  sentence-word-stats  Read-only: 造句词账体检，哪些词放进句子里调不出来 (--top N)
  sentence-review-bank   回炉变形句库管理 (--dump / --merge 补批 / --file 覆盖)
  plan-config       View / change daily sentence quotas (no redeploy needed): --set / --reset
  listening-goal    View / change listening progress-bar goals in minutes: --set / --reset
  sentence-import   Pull one lesson's sentences out of the 汇编 docs into the bank (--lesson N, --apply)
  lesson-status     One-shot check: 知识点 / 汇编 / 单词 / 句库 四件套齐不齐 (--lesson N | --all)
  user              Manage login accounts: list | approve <uid> | set-role <uid> <role> | disable <uid> | rename <uid> <name>
  analytics-compact Compact daily analytics events into one _events.json per day (--date / --days N / --all)

Global flags:
  --lang string   Language code: ja (Japanese), en (English), fr (French) (required)

Examples:
  jrp --lang ja import < archive.md
  jrp --lang ja add-words --input words.json
  jrp --lang ja gen-plan --output outputs/review.xlsx
  jrp --lang ja export-hard
  jrp --lang ja export-hard --min-accuracy 0.5 --min-reviews 3
  jrp --lang ja export-hard --register
  jrp --lang ja record --input results.json
  jrp --lang ja record --input results.json --hard
  jrp --lang ja update-def --input def.json
  jrp --lang ja update-word --input word.json
  jrp --lang ja stats --days 7
  jrp --lang ja save-lesson --file lesson.md --name 第9课知识点.md
  jrp --lang ja list-knowledge
  jrp --lang ja get-knowledge --name 第8课知识点.md
  jrp --lang ja plan-config
  jrp --lang ja plan-config --set sentence_review_count=24
  jrp --lang ja lesson-status --lesson 19
  jrp --lang ja sentence-import --lesson 19
  jrp --lang ja sentence-import --lesson 19 --apply
  jrp --lang ja user list
  jrp --lang ja user approve u_7f3a2b9c
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(1)
	}

	// Parse global --lang flag
	var lang string
	var cmd string
	cmdArgs = []string{}

	// Find --lang and command
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if arg == "--lang" && i+1 < len(os.Args) {
			lang = os.Args[i+1]
			i++
		} else if arg == "-h" || arg == "--help" {
			fmt.Print(usage)
			os.Exit(0)
		} else if !strings.HasPrefix(arg, "--") && cmd == "" {
			cmd = arg
		} else {
			cmdArgs = append(cmdArgs, arg)
		}
	}

	if cmd == "" {
		fmt.Print(usage)
		os.Exit(1)
	}

	// encrypt-env / decrypt-env only touch local files and do not need a language.
	if cmd != "encrypt-env" && cmd != "decrypt-env" {
		if lang == "" {
			fmt.Fprintln(os.Stderr, "Error: --lang is required")
			fmt.Print(usage)
			os.Exit(1)
		}

		if _, ok := LangConfigs[lang]; !ok {
			fmt.Fprintf(os.Stderr, "Error: unsupported language '%s'. Supported: ja, en, fr\n", lang)
			os.Exit(1)
		}
	}

	// Re-parse cmdArgs as flags for the specific command
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)

	switch cmd {
	case "import":
		runImport(fs, lang)
	case "add-words":
		runAddWords(fs, lang)
	case "gen-plan":
		runGenPlan(fs, lang)
	case "export-hard":
		runExportHard(fs, lang)
	case "record":
		runRecord(fs, lang)
	case "update-def":
		runUpdateDef(fs, lang)
	case "update-word":
		runUpdateWord(fs, lang)
	case "normalize-words":
		runNormalizeWords(fs, lang)
	case "dedupe":
		runDedupe(fs, lang)
	case "merge-words":
		runMergeWords(fs, lang)
	case "stats":
		runStats(fs, lang)
	case "save-lesson":
		runSaveLesson(fs, lang)
	case "list-knowledge":
		runListKnowledge(fs, lang)
	case "get-knowledge":
		runGetKnowledge(fs, lang)
	case "word-meta":
		runWordMeta(fs, lang)
	case "word-note":
		runWordNote(fs, lang)
	case "encrypt-env":
		runEncryptEnv(fs, lang)
	case "decrypt-env":
		runDecryptEnv(fs, lang)
	case "serve":
		runServe(fs, lang)
	case "sentence-migrate":
		runSentenceMigrate(fs, lang)
	case "sentence-lint":
		runSentenceLint(fs, lang)
	case "sentence-bank":
		runSentenceBank(fs, lang)
	case "sentence-preview":
		runSentencePreview(fs, lang)
	case "judge-prompt":
		runJudgePrompt(fs, lang)
	case "refine-prompt":
		runRefinePrompt(fs, lang)
	case "refine-config":
		runRefineConfig(fs, lang)
	case "sentence-review-todo":
		runSentenceReviewTodo(fs, lang)
	case "sentence-review-stats":
		runSentenceReviewStats(fs, lang)
	case "sentence-review-weak":
		runSentenceReviewWeak(fs, lang)
	case "sentence-word-stats":
		runSentenceWordStats(fs, lang)
	case "sentence-review-bank":
		runSentenceReviewBank(fs, lang)
	case "plan-config":
		runPlanConfig(fs, lang)
	case "listening-goal":
		runListeningGoal(fs, lang)
	case "sentence-import":
		runSentenceImport(fs, lang)
	case "lesson-status":
		runLessonStatus(fs, lang)
	case "dump-lexicon":
		runDumpLexicon(fs, lang)
	case "circle":
		runCircle(fs, lang)
	case "user":
		runUser(fs, lang)
	case "word-bank":
		runWordBank(fs, lang)
	case "analytics-compact":
		runAnalyticsCompact(fs, lang)
	case "study-plan":
		runStudyPlan(fs, lang)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", cmd)
		fmt.Print(usage)
		os.Exit(1)
	}
}

// cmdArgs holds the command-specific arguments (flags) parsed from the command line.
var cmdArgs []string

// outputResult writes a JSON result to stdout.
func outputResult(result interface{}) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(result)
}
