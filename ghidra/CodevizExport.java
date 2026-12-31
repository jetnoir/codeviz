// CodevizExport.java - Ghidra headless postScript for codeviz.
//
// For every real function: decompile it, and write the decompiled C line by line together with
// the address ranges Ghidra's decompiler ties to each line, plus every machine instruction
// (address, mnemonic, operands, length, flow kind, jump target, call target name).
// That is the "which line became which instructions" link for a binary with no source.
//
// Args: out=<file.json> [max=<n functions>]
// A function Ghidra cannot decompile is still exported, with its instructions and a one-line note in place of
// the C. The counts written at the end (total, thunks, failed) let the caller explain an empty result.
//
// @category Codeviz
import ghidra.app.script.GhidraScript;
import ghidra.app.decompiler.*;
import ghidra.app.decompiler.component.DecompilerUtils;
import ghidra.program.model.address.*;
import ghidra.program.model.data.Pointer;
import ghidra.program.model.listing.*;
import ghidra.program.model.symbol.*;
import com.google.gson.stream.JsonWriter;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.*;

public class CodevizExport extends GhidraScript {

    private String calleeName(Address to) {
        if (to == null) return null;
        Function f = getFunctionAt(to);
        if (f == null) {
            // call through a pointer (e.g. GOT slot): follow it once
            Data d = getDataAt(to);
            if (d != null && d.getDataType() instanceof Pointer && d.getValue() instanceof Address) {
                f = getFunctionAt((Address) d.getValue());
            }
        }
        if (f == null) return null;
        if (f.isThunk()) {
            Function t = f.getThunkedFunction(true);
            if (t != null) f = t;
        }
        return f.getName();
    }

    private boolean isExternalCallee(Address to) {
        if (to == null) return false;
        Function f = getFunctionAt(to);
        if (f == null) {
            Data d = getDataAt(to);
            if (d != null && d.getDataType() instanceof Pointer && d.getValue() instanceof Address) {
                f = getFunctionAt((Address) d.getValue());
            }
        }
        if (f == null) return false;
        if (f.isThunk()) {
            Function t = f.getThunkedFunction(true);
            if (t != null) f = t;
        }
        return f.isExternal();
    }

    @Override
    public void run() throws Exception {
        String out = null;
        int max = Integer.MAX_VALUE;
        String[] a = getScriptArgs();
        for (int i = 0; i < a.length; i++) {
            String s = a[i];
            if (s.startsWith("out=")) out = s.substring(4);
            else if (s.startsWith("max=")) max = Integer.parseInt(s.substring(4));
            else if (s.equals("out") && i + 1 < a.length) out = a[++i];
            else if (s.equals("max") && i + 1 < a.length) max = Integer.parseInt(a[++i]);
        }
        if (out == null || out.isEmpty()) throw new IllegalArgumentException("CodevizExport: out=<file.json> is required");

        DecompInterface d = new DecompInterface();
        d.toggleCCode(true);
        d.toggleSyntaxTree(true);
        d.openProgram(currentProgram);
        Listing listing = currentProgram.getListing();

        int n = 0, failed = 0, total = 0, skipped = 0;
        String firstError = null;
        try (JsonWriter w = new JsonWriter(new OutputStreamWriter(new FileOutputStream(out), StandardCharsets.UTF_8))) {
            w.beginObject();
            w.name("program").value(currentProgram.getName());
            w.name("language").value(currentProgram.getLanguageID().getIdAsString());
            w.name("compiler").value(currentProgram.getCompiler());
            w.name("format").value(currentProgram.getExecutableFormat());
            w.name("sha256").value(currentProgram.getExecutableSHA256());
            w.name("ghidra").value(getGhidraVersion());
            w.name("functions").beginArray();
            FunctionIterator it = currentProgram.getFunctionManager().getFunctions(true);
            while (it.hasNext() && !monitor.isCancelled() && n < max) {
                Function f = it.next();
                total++;
                if (f.isThunk() || f.isExternal()) { skipped++; continue; }
                DecompileResults r = d.decompileFunction(f, 60, monitor);
                boolean ok = r != null && r.decompileCompleted() && r.getCCodeMarkup() != null;
                w.beginObject();
                w.name("name").value(f.getName());
                w.name("addr").value(f.getEntryPoint().getOffset());
                w.name("lines").beginArray();
                if (!ok) {      // keep the function: its machine code is still worth seeing
                    failed++;
                    String why = r == null ? "no result" : String.valueOf(r.getErrorMessage()).replace('\n', ' ').trim();
                    if (firstError == null) firstError = why;
                    w.beginObject();
                    w.name("t").value("/* Ghidra could not rebuild the C for this function" + (why.isEmpty() ? "" : ": " + why) + " */");
                    w.name("r").beginArray(); w.endArray();
                    w.endObject();
                }
                List<ClangLine> lines = ok ? DecompilerUtils.toLines(r.getCCodeMarkup()) : new ArrayList<ClangLine>();
                for (ClangLine line : lines) {
                    StringBuilder sb = new StringBuilder(line.getIndentString());
                    List<long[]> ranges = new ArrayList<>();
                    for (ClangToken t : line.getAllTokens()) {
                        String tx = t.getText();
                        if (tx != null) sb.append(tx);
                        Address lo = t.getMinAddress(), hi = t.getMaxAddress();
                        if (lo != null) ranges.add(new long[] { lo.getOffset(), hi == null ? lo.getOffset() : hi.getOffset() });
                    }
                    w.beginObject();
                    w.name("t").value(sb.toString());
                    w.name("r").beginArray();
                    for (long[] rg : ranges) { w.beginArray(); w.value(rg[0]); w.value(rg[1]); w.endArray(); }
                    w.endArray();
                    w.endObject();
                }
                w.endArray();
                w.name("ins").beginArray();
                InstructionIterator ii = listing.getInstructions(f.getBody(), true);
                while (ii.hasNext()) {
                    Instruction ins = ii.next();
                    String full = ins.toString();
                    String mn = ins.getMnemonicString();
                    String ops = full.length() > mn.length() ? full.substring(mn.length()).trim() : "";
                    FlowType ft = ins.getFlowType();
                    w.beginObject();
                    w.name("a").value(ins.getAddress().getOffset());
                    w.name("m").value(mn.toLowerCase());
                    w.name("o").value(ops);
                    w.name("n").value(ins.getLength());
                    String k = ft.isCall() ? "call" : ft.isTerminal() ? "ret" : ft.isJump() ? (ft.isConditional() ? "jcc" : "jmp") : "";
                    if (!k.isEmpty()) w.name("k").value(k);
                    Address[] flows = ins.getFlows();
                    Address to = flows != null && flows.length > 0 ? flows[0] : null;
                    if (to == null && ft.isCall()) {
                        for (Reference ref : ins.getReferencesFrom()) {
                            if (ref.getToAddress() != null && ref.getToAddress().isMemoryAddress()) { to = ref.getToAddress(); break; }
                        }
                    }
                    if (to != null && (ft.isJump() || ft.isCall())) {
                        w.name("t").value(to.getOffset());
                        if (ft.isCall() || !f.getBody().contains(to)) {
                            String cn = calleeName(to);
                            if (cn != null) {
                                w.name("s").value(cn);
                                if (isExternalCallee(to)) w.name("x").value(1);
                            }
                        }
                    }
                    w.endObject();
                }
                w.endArray();
                w.endObject();
                n++;
            }
            w.endArray();
            w.name("failed").value(failed);
            w.name("total").value(total);
            w.name("thunks").value(skipped);
            if (firstError != null) w.name("first_error").value(firstError);
            w.endObject();
        }
        d.dispose();
        println("codeviz: exported " + n + " functions (" + failed + " without C), " + skipped + " thunks skipped, of " + total + " -> " + out);
    }
}
