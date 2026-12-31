# How to use codeviz

## Installing

Run `codeviz-setup.exe` and choose Yes. It installs for you only (no administrator password), adds codeviz to the Start menu, and offers to start it. If Windows says it doesn't recognise the program, choose **More info**, then **Run anyway**: that message appears because the program isn't signed.

To remove it, go to **Settings > Apps > Installed apps**, find codeviz and choose **Uninstall**. The pages you built stay in Documents\codeviz.

## The app

Open codeviz from the Start menu (or double-click `codeviz.exe`). The home screen has three boxes.

| Box | You give it | You get |
|---|---|---|
| **From source** | A C or C++ file (and, if it needs them, compiler flags such as `-I D:\project\include`) | The code against its machine code, plain and optimised |
| **From a program** | Any `.exe`, `.dll` or other binary. No source needed | A city of its functions, each one openable. Takes a minute or two |
| **Compare two versions** | An old and a new file. Switch between **Source files** and **Programs** | Exactly what changed, with new checks flagged |

- **Choose…** opens the normal Windows file picker. You can also paste a path into the box.
- While it works, a bar at the top shows what it's doing and for how long. If something goes wrong, the reason appears there (for a compile error, the compiler's own message).
- When it finishes, the page opens in the same window. **← All pages** (top right) takes you back.
- **Your pages** lists everything you've built. **Open** shows it, **Folder** opens its folder in Explorer, **Delete** removes it (it asks once more first).
- The three dots under the title show whether the **C compiler**, **Ghidra** and **Java** were found. A red one says what's missing. Fix paths under **Settings** at the bottom.
- Building a page with the same name as an old one replaces it.

To put a page on the web, publish its folder from **Your pages → Folder** (or ask Claude to publish it).

## If it says "That didn't work"

The bar at the top gives the reason. The common ones:

| It says | What it means | What to do |
|---|---|---|
| **…found no code in it** | Ghidra opened the file, but there are no functions inside. It holds only data or resources (a `.mui` language file, a resource-only DLL), or it is packed or encrypted, or it is an installer wrapping the real program | Pick the real program. For an installer, install or unpack it first and choose the `.exe` inside |
| **…is packed with UPX** | The program is compressed with UPX and only unpacks itself when run. codeviz can unpack a copy for you, without running it, if it can find the UPX tool | Get UPX from upx.github.io. Put `upx.exe` beside `codeviz.exe`, or set its location under Settings. Then try again. (On this PC it is already beside the portable `D:\codeviz\codeviz.exe`. An installed copy needs its location set under Settings) |
| **…is protected with** Themida, VMProtect, ASPack… | The code is encrypted and only appears in memory while the program runs. It can't simply be reversed | Open an unpacked or dumped copy instead. Dumping means running the program, which should only be done in an isolated virtual machine. codeviz does not do it |
| **…is a .NET program** | Its code is .NET bytecode, not machine code, so there is nothing for codeviz to show. Not supported yet | Use a .NET decompiler such as ILSpy |
| **…is not a kind of program Ghidra can open** | The file isn't a compiled program (a document, script, picture, archive…) | Choose an `.exe`, `.dll`, `.sys`, `.so`, `.o` or similar |
| **compiling … failed**, followed by compiler messages | The C file didn't compile on its own. Usually a missing include folder or define | Add the flags it needs, for example `-I D:\project\include` |
| **source mode needs a C compiler** | No WSL distribution with gcc was found | Install WSL and gcc, or set the distribution under Settings |
| **Ghidra was not found** | The Ghidra folder isn't where codeviz looked | Set it under Settings |

A function Ghidra can't turn back into C is still shown: you get its machine code with a one-line note in place of the C.

## Reading a page

### What you're looking at

- **The strip on the ground is the code.** One bar per line. Taller and greener means that line turned into more machine instructions. Comments lie flat; lines an `#if` switched off are tinted red.
- **The towers are the machine code.** One block per instruction, function entry at the bottom, coloured by what the instruction does, as wide as its size in bytes. A very long function wraps into several stacks side by side.
- **The threads join them.** Each runs from an instruction to the line it came from.
- **Red arcs** beside a tower are jumps (ifs and loops). **Blue arcs** fly off to the functions it calls.
- **Orange** marks a call worth a second look (`strcpy`, `memcpy`, `recv`…). Not a bug, just where a reviewer looks first.

### Moving around

| Do this | To |
|---|---|
| Drag | Rotate |
| Scroll / pinch | Zoom |
| Right-drag (two fingers on a phone) | Slide sideways |
| Hover a bar or block | See the line and its instructions |
| Click / tap | Pin it (tap empty space to unpin) |
| **Line** + Go | Jump to a line |
| **Reset view** | Back to the start |

The buttons under "Things worth a look" fly you to the interesting lines. If nobody wrote a tour, the page picks its own: risky calls, the busiest lines, a loop, the return.

## Pages made from source

Two or more buttons at top left (for example **gcc -O0** and **gcc -O2**) switch between builds of the same code. Unoptimised, the threads run in tidy order. Optimised, they tangle and the towers shrink. "What the compiler did", below the model, lists what changed, including lines whose code vanished when optimised.

## Pages made from a binary (no source)

- **You start in a city.** Each building is one function: taller means more instructions, wider means more lines. Orange buildings call something worth a second look.
- **Find things** with the search box. It matches function names and the calls they make, so typing `memcpy` lists every function that calls it.
- **Tap a building** (or a row) to open that function. **← All functions** takes you back.
- Inside a function, the ground strip is **Ghidra's reconstruction** of the C, not the author's code. Names like `FUN_00103b90` are placeholders.
- **Teal balls are other functions in the same program.** Tap one to jump into it. Blue balls are library calls.
- Rows marked **nearby** (faded) are instructions Ghidra didn't tie to a line itself. They're attached to the closest line that is. Unfaded rows are direct.
- The link in the address bar remembers which function you have open, so you can send someone straight to it.

## Diff pages (two versions compared)

- **Green is new, red is old.** On the ground, green lines were added and red lines removed. In the towers, green blocks exist only in the new build and red only in the old. Everything that's the same is faded.
- **Changed functions have two towers**, labelled old and new, side by side. Unchanged ones have one.
- **Start with the card at the top of the side panel.** It says how much changed and flags the big signals: a new check ("gained a compare-and-branch"), calls added or dropped.
- **The tour buttons jump to each changed spot.** The side panel shows the lines around it with `+` and `−` in the margin, and each instruction row is tagged old or new.
- **Changes only** (top bar) switches the fading off, so you see the full code in its normal colours.
- **For binaries you start in a city:** amber = changed, green = new, red = removed, grey = the same. Changed functions are listed first.
- **"Edited, but compiles the same"** in the findings means the text changed and the machine code didn't: a rename, a comment or a tidy-up.
- The highlight colour is blue on these pages, since red and green are taken.

## Security lens (STRIDE and CIA)

Every page has one. Press **Security lens** in the top bar.

- **Flags** mark the threats the code has to deal with, coloured by STRIDE letter: **S**poofing, **T**ampering, **R**epudiation, **I**nformation disclosure, **D**enial of service, **E**levation of privilege.
- **Tap a flag or a coloured line** for its card: what could go wrong, what the code does, advice, and which of **C**onfidentiality, **I**ntegrity and **A**vailability is at stake.
- Each card has a verdict: **Handled**, **By design** or **Worth watching**.
- **Every letter is its own switch.** Tap **none**, then one letter, to see it alone. **all** brings everything back.
- **For a program, the lens works on the city too.** Each building takes the colour of its most pressing threat, and the list is sorted with the most "worth watching" first. Open a building to see the exact lines.
- Below the model there is a one-page summary: STRIDE tiles, findings grouped by C / I / A, and a table.

**Where the findings come from**

- **Automatic (every page).** The lens looks at what the code *calls* and sorts it into about twenty kinds: copies with no size limit, copies with a caller-supplied size, outside input, data sent out, memory asked for and given back, programs started, privileges changed, files, network, weak random numbers, and so on. It also recognises protection the build already has, such as size-checked copies and stack guards. On a comparison page it flags a check that is new in this version. It knows Linux and Windows names.
- **Hand-written (when someone has done the work).** A page can carry findings written for that code, which replace the automatic ones. The icmp.c page has twelve. Add your own with `--extras`.

Automatic findings say **"found automatically"** on the card. They are a list of places to look, not a verdict: the lens can see that code calls `memcpy`, not whether the size was checked first. "Worth watching" is a question for you to answer.

## Good to know

- Your choices (build, lens, filters) are remembered per page.
- If 3D can't draw, the lists and findings below still work.
