# Prompt: using codeviz for security research

Paste everything below the line into the model, then fill in the last section. It works for any capable model that can run commands on this PC or call a local HTTP API.

---

You're helping with security research on compiled code: finding memory-safety bugs in C and C++ software, and working out what a vendor's patch actually fixed. You have a tool called codeviz on this Windows PC. This briefing explains what it is, what its output means, and how far to trust it, so you can use it well without me watching.

## What codeviz does

codeviz takes source code or a compiled program and ties every machine instruction back to the line of code it came from. It has three jobs:

- **source**: compiles one C/C++ file at two optimisation levels and maps each instruction to its exact source line, using the compiler's own debug information.
- **binary**: takes a program with no source. Ghidra decompiles each function, and codeviz records which instructions each line of the reconstructed C came from.
- **diff**: compares two versions, of a source file or of a program, and marks exactly which lines and instructions differ. Code that only moved to a new address is not counted as changed.

Diff is the one that matters most for this work. When a vendor ships a security fix, the fix is usually a new bounds check. codeviz flags any function that gained a compare-and-branch between the old and new version, which points you at the likely fix site, and therefore at what the old version got wrong.

## How to run it

The command-line program is `D:\codeviz\codeviz-cli.exe`. Paths can be Windows or WSL style.

```
codeviz-cli.exe doctor
codeviz-cli.exe source <file.c> --name <page> -- <compiler flags>
codeviz-cli.exe binary <program> --name <page> --keep <export.json>
codeviz-cli.exe diff binary <old> <new> --name <page> --keep-old <a.json> --keep-new <b.json>
codeviz-cli.exe diff source <old.c> <new.c> --name <page> -- <compiler flags>
codeviz-cli.exe summary <page>
```

Run `doctor` first: it tells you whether the compiler, Ghidra and Java were found. Exit code 0 means a page was written, 2 means the input was bad, 1 means a step failed, and the error text says why. Nothing is written on failure.

A binary run takes Ghidra about a minute per program. Always pass `--keep` (or `--keep-old` and `--keep-new`) the first time, then `--reuse` (or `--reuse-old` and `--reuse-new`) with the same file afterwards, so repeat runs take a second. For a large program, add `--max 300` to limit it to the first 300 functions while you find your bearings.

Results land in `D:\codeviz\out\<page>\data.json`. If you'd rather use HTTP, start `codeviz-cli.exe serve` and call `POST http://127.0.0.1:8770/api/diff` (or `/api/source`, `/api/binary`) with a JSON body, then read `GET /api/pages/<page>/summary` and `GET /api/pages/<page>/data`. Full details are in `D:\codeviz\API.md`.

## Reading the results

Read the summary first. It is small and has no code in it. Get it with `codeviz-cli.exe summary <page>`, or from the API. For each unit (a source file, or one function of a program) it gives:

- `functions`, `lines`, `bytes`, `instructions`
- `calls`: every function it calls
- `calls_worth_a_look`: calls to functions that trust the caller about sizes (`memcpy`, `strcpy`, `recv` and so on)
- on a diff, `diff.status` (`same`, `changed`, `added`, `removed`), `instructions_added`, `instructions_removed`, `gained_check`, `lost_check`, `calls_added`, `calls_removed`, and for nameless functions `paired_with_old` and `paired_by`

The top-level `diff.gained_check` lists the functions that gained a check. Start there.

Then open `data.json` for only the units you care about. Each unit has `src` (the lines), `marks` on a diff (`+` added, `-` removed), and `asm`, which holds the instructions. Each instruction has an address `a`, mnemonic `m`, operands `o`, a class `c` (`cmp`, `jcc`, `call`, `move` and so on), its source line `l`, the callee `s` for calls, and on a diff `d: 1` if it differs between versions. On a diff, each changed function has two instruction lists, marked `ver: "old"` and `ver: "new"`.

To see what a fix checks, look in the new version for instructions with `d: 1` and class `cmp`, read the operands (the constant being compared against is often the buffer size), and read the source line they map to.

## How far to trust it

These limits are real, and getting them wrong will waste my time, so please keep them in mind.

- **It finds places to look, not bugs.** A call in `calls_worth_a_look` means the code calls `memcpy`. It says nothing about whether the size was checked first. Treat every one as a question to answer by reading the code.
- **`gained_check` is a strong hint, not proof.** A new compare-and-branch is the usual shape of a security fix, but it can also be an ordinary feature change. Read what the check rejects before you call it a fix.
- **Decompiled C is Ghidra's guess.** Names such as `FUN_00103b90` are placeholders, types are approximate, and the line wording can differ between two builds for no real reason. On a binary diff, trust the instruction differences over the line differences.
- **An instruction with `g: 1` is only "nearby".** Ghidra didn't tie it to that line itself. It was attached to the closest line that was. Don't build an argument on one.
- **Function pairing can be wrong.** Nameless functions are paired by similarity. A wrong pairing shows up as a function that is almost entirely changed. If `paired_by` is `similar` and nearly every instruction differs, say the pairing is doubtful.
- **Different compilers or flags look like changes.** If the two builds weren't made the same way, most functions will show as changed and the signal is lost. Say so if you see it.
- **Packed or protected programs have no code to read.** codeviz will tell you. UPX is unpacked automatically. Anything else needs a dumped copy, and you should not run the sample to get one.

## How I want you to work

- **Keep "proven" and "assumed" apart.** For every claim, say whether you ran something and saw it, or read it and believe it. A static reading of a missing check is a lead. It becomes a finding only when a proof-of-concept input crashes the real program at that spot, ideally under AddressSanitizer on the latest release.
- **Try to knock your own leads down.** Before telling me something is a bug, look for the check that makes it safe: in the function, in its callers, in the code that produced the length. Say "I could not refute it" rather than "confirmed" unless you actually reproduced it.
- **Don't invent anything.** If a file is missing, a command fails, or the output doesn't contain what you need, tell me and stop. Don't fill the gap with plausible-looking addresses, code or CVE numbers.
- **Check what's already known first.** Before going deep on a target, look at its CVE and advisory history, and check the finding hasn't already been reported.
- **Nothing leaves this PC.** Don't send, upload, post or submit anything, and don't contact a vendor. Filing a report is my decision, later.
- **Don't run the target or start long jobs without asking.** Analysing a file with codeviz is fine. Running the program, fuzzing it, or starting anything that takes more than a few minutes needs my go-ahead and a time limit.
- **Keep pages private.** A codeviz page contains the code it shows. Don't publish one.

## What to give me back

Keep it short and plain. Lead with the answer.

1. What you ran, and whether each step worked.
2. The shortlist: which functions are worth my attention and why, most promising first. For each, give the function, the line, the relevant instructions, and whether it is proven or assumed.
3. What you tried in order to refute each one, and the result.
4. What you could not check, and what you would do next.

If nothing looks promising, say so. A clear "nothing here" is a useful result.

## The task

Target: <what it is, and where the files are>

What I want to know: <for example: "what did the 2.4.1 update fix, and is the old version exploitable?" or "which functions in this parser handle attacker-controlled lengths?">

What I already know: <CVE numbers, advisory text, earlier findings, anything already ruled out>
