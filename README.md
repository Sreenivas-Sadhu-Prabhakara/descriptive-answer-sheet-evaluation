# Descriptive Answer-Sheet Evaluation

Part of **Open MSME**, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

A local workflow for marking handwritten descriptive answers at a coaching centre. It replaces sending scanned booklets around on WhatsApp. Scanned booklets are split into answers by a page template, and each answer goes to its assigned evaluator beside the model answer and rubric. Evaluators annotate the page and mark per criterion. Answers can be blind second-marked, and a moderator settles outliers. Each student gets an annotated copy and a topic-wise weakness picture.

One Go binary, standard library only. It runs on your own machine and makes no outbound network connection.

## What it does

- **Tests and rubrics.** Each question has a topic, the question as set, a model answer with marking notes, rubric criteria with maximum marks, the booklet pages it is written on (the page template), a first evaluator and an optional second evaluator. Each test has a marking step (0.25, 0.5 or 1), a moderation tolerance, a reconciliation rule and a moderator.
- **Scanned booklets split into answers.** You upload one JPEG or PNG per page, in page order (files are sorted by name, numbers counted properly, and the order is shown before upload). The test's page template assigns pages to questions. Pages past the template, such as extra sheets, belong to no answer until someone attributes them. The booklet's result cannot be final while any page is unattributed. Pages can also be set as rough work, blank or cover.
- **Routing.** Each evaluator chooses themselves and sees a queue with three kinds of entry: answers assigned to them, answers sent back because their pages changed, and, for the moderator, the disagreements. Answers they have already marked are listed separately, to open for correction.
- **Annotations and per-criterion marks.** Evaluators click on the page to place ticks, crosses, queries and numbered notes, then give a mark for every criterion, plus feedback. Marks are validated against the rubric: never above the maximum, always in the step. "Not attempted" is an explicit choice. An unmarked criterion is refused, never read as 0.
- **Second marking and moderation.** On a double-marked question the second evaluator is not shown the first marking. If the two totals differ by more than the tolerance, or one evaluator says "not attempted" and the other gives marks, the answer goes to the moderator, who must give a reason. Within tolerance, either the first evaluator's marks stand, or each criterion is averaged and rounded half-up to the step; the copy shows the unrounded mean. An evaluator-drift table shows each evaluator's mean difference from their co-marker.
- **Annotated copy.** A printable page per booklet (print or save as PDF) shows the page images with the marks drawn on them, the per-criterion marks, how each mark was decided, the feedback, and the topic analytics. It is stamped **PROVISIONAL**, with the reasons listed, until every answer is final and every page was read.
- **Weakness analytics.** Per student, across all tests, by topic and by rubric criterion, against the batch, from final answers only.
- **Marks CSV** per test. A mark that is not final is left blank with its state beside it, never 0.

## Who it's for

UPSC / State PSC, judiciary, banking-descriptive and board-exam coaching centres that grade handwritten subjective answers, with anything from one evaluator to a small panel.

## How this tool could mislead you, and what it does about each

| Risk | What the tool does | Tests |
|---|---|---|
| An answer continued on an extra sheet goes unread, or a page sits under the wrong question | Unattributed pages block a final result. So does a booklet with fewer pages than the template, because a page lost in the scanner shifts every later page under the wrong question. Every marking records the pages it saw, so moving a page into or out of a marked answer makes that marking *stale*, sends it back to the evaluator, and the warning names it | `TestExtraSheetBlocksResultUntilAttributed`, `TestTemplateChangeNamesMarkedAnswers`, `TestRoughWorkPageIsAttributedNotLost`, `TestShortBookletIsNeverFinal` |
| A part-marked script reads as a low final score | Only *final* answers count. An incomplete booklet shows "so far" and is never called a result. "Not attempted" is an explicit choice; a blank criterion is refused. A question with nobody assigned is reported | `TestUnmarkedIsNotZero`, `TestNotAttemptedIsAnExplicitZero`, `TestQuestionWithNobodyAssignedIsReported` |
| A rubric or policy changed after marking rewrites past results | Once a test has any marking, its step, tolerance and reconciliation rule are locked, and so are a marked question's criteria and maxima (wording can still change). Each marking keeps a snapshot of the rubric it was given against | `TestRubricLockedOnceMarked`, `TestScoresValidatedAgainstRubric`, `TestForgedIDsCannotCollide` |
| Moderation hides a disagreement | Blind second marking. One evaluator cannot make both markings of an answer, even after the questions are reassigned. A gap beyond tolerance is never averaged and needs a moderator with a reason. A moderation decision is stale once either marking is corrected. Every final mark carries its basis (marked once / double-marked within tolerance / moderated) | `TestDiscrepancyBeyondToleranceNeedsModerator`, `TestToleranceBoundaryIsExact`, `TestAttemptedDisagreementGoesToModerator`, `TestOneEvaluatorCannotHoldBothMarkings`, `TestUploadMarkModerateAndCopy` |
| A mark is silently overwritten | The assessment log is append-only. A correction names the entry it replaces and must give a reason, and the original stays in the history. The current marking is found by following those links, not by the order entries were recorded in, so a correction recorded late gives the same result | `TestCorrectionSupersedesAndKeepsHistory`, `TestReplayOrderDoesNotChangeResult` |
| Analytics call a weakness on thin or split data | Topics and criteria are matched without case, spaces or punctuation, and the spellings used are shown. A topic is called a weakness only with at least 2 final answers in it, and only when it sits at least 5 percentage points below the student's other topics put together. Pending answers are left out and counted separately, and every share is shown with the marks behind it | `TestAnalyticsMergesLookAlikesAndRefusesThinData`, `TestWeakestNeedsToBeBelowOwnLevel`, `TestSmallDipIsNotAWeakness` |

Also: look-alike evaluator names or roll numbers are refused, a student has one live booklet per test (a wrong upload is withdrawn with a reason, not deleted), non-image uploads are refused, and a damaged or empty data file is refused at start-up rather than opened as empty.

## Rules it implements

No statute or regulation governs how a private coaching centre marks its own test series. This tool implements no legal rule and makes no claim that its use satisfies any examining body's standards. Every rule it applies is either your centre's own policy, which you set, or a fixed choice of this tool, stated here:

| Rule | Whose | Where it is set |
|---|---|---|
| Marking step 0.25 / 0.5 / 1 | your centre | the test |
| Moderation tolerance, % of the question's marks; a gap *greater* than it goes to the moderator | your centre (no default: you must type it) | the test |
| Reconciliation within tolerance: first marking stands, or mean per criterion rounded half-up to the step | your centre | the test |
| A weakness needs at least 2 final answers in the topic, and a share at least 5 points below the student's other topics put together | this tool (`MinQuestionsToJudge`, `WeakMargin10` in `internal/marking/analytics.go`) | fixed |
| Evaluator drift is "too few" below 5 shared answers | this tool | fixed |

No web sources were needed: nothing printed by this tool is a statutory rate, form or deadline.

## Install and run

You need Go 1.25 or later.

```sh
go build
./descriptive-answer-sheet-evaluation                      # http://127.0.0.1:8080
./descriptive-answer-sheet-evaluation -addr 127.0.0.1:9000 -data /path/to/centre-data.json
```

Open the address in a browser. The data file is created on the first save. The page images go in a folder beside it, named after it (`centre-data-scans/`). Back up the two together.

Tests: `gofmt -l . && go vet ./... && go test ./...`

## Your data and who can read it

- Everything stays on this machine. The data file holds tests, students' names and roll numbers, and every assessment with its feedback and annotations. The scans folder holds the students' handwriting. Both are created readable and writable by the operating-system account that runs the tool (mode 0600 / 0700), and by nobody else on the machine. An administrator account can still read them.
- **There are no logins.** Anyone who can open the tool's address can act as any evaluator and see every mark, including the first marking a second evaluator is not shown. Blind second marking is enforced in the evaluator's screen, not against a determined user. It listens on `127.0.0.1` by default. If you start it on a network address so evaluators can use their own laptops, everyone on that network can do everything.
- Exports are named after the test code (`marks-gs2m3.csv`), never after a student.

## Scope and accuracy: what it does not do

- **No OCR and no detection of question numbers.** "Auto-split" means split by your page template. If students write answers out of order, attribute those pages by hand.
- **No PDF input.** Scan to one JPEG or PNG per page, or save a PDF as page images first.
- **No internal choice ("attempt any 5 of 8").** Every question on a test counts towards its maximum. A question the student chose not to answer must be marked not attempted, and it counts as 0 of its marks in the total, the percentage and the weakness analytics. For a paper with choice, the totals this tool prints will be out of the wrong maximum.
- **No logins, roles or audit of who clicked.** An entry records the evaluator chosen in the screen, not a verified identity.
- **No cross-device sync.** Evaluators on other machines can use it only by opening this one machine's address over your own network (see above). There is no cloud.
- **No sending.** Copies are printed or saved as PDF by you and handed over by you.
- Placing an annotation needs a mouse or touch: there is no keyboard-only way to put a mark at a point on the page. Marks, feedback and every other step are keyboard-accessible.
- A draft (annotations, marks typed but not yet recorded) is kept in this browser's local storage until it is recorded. A different browser will not see it.
- The tool does not tell you whether your rubric, model answer or tolerance is any good. It applies them consistently and shows its working.

## Licence

MIT. See `LICENSE`.
