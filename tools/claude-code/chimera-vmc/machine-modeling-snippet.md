# For blender-machine-modeling's SKILL.md

Paste the section below into `blender-machine-modeling/SKILL.md`, after section 6 (the markup round). It says
where each `chimera vmc` call goes in that round loop; the `chimera-vmc` skill has the commands in full. Install
the `chimera-vmc` skill first (README.md in this folder).

---

## 6b. The visual memory (ChimeraVMC)

Chimera keeps every round outside the conversation (`renders/vmc/`): the same renders from frozen cameras, what
each round changed, measured, and the fixes the user accepted (**settled**: asked for in one markup, not marked
again in the next). A later round that changes a settled part without being asked is caught, whatever a
compaction kept. Use it on every project with a `renders/vmc/` folder; the `chimera-vmc` skill has the commands.

**Once, at project start or now:** list the matched cameras' views with their photos' shapes, save the state at
rest, then `chimera vmc init` (views, targets, `--main`) and `chimera vmc brief … --formula claude --tokens 3000`:

```python
import bpy, mm_rig
for o in sorted(bpy.data.objects, key=lambda o: o.name):
    if o.name.startswith('Cam_Match_') and 'mm_res' in o:
        W, H = o['mm_res']; s = 1024 / max(W, H)
        print('--view camera=%s@%dx%d' % (o.name, round(W * s), round(H * s)))
with mm_rig.zero_pose():   # the memory's state: at rest, the same pose every round
    bpy.ops.wm.save_as_mainfile(filepath='/abs/path/<Machine>/renders/vmc_state.blend', copy=True, compress=True)
```

**In the round loop of section 6:**

- **Before step 1, every round and after every compaction:** read `renders/vmc/brief.md` and its pictures before touching the model. BROKEN lines first. The settled list is what the user already accepted.
- **Step 4 (read the markup):** the parts `idlookup` finds under red strokes on MODEL panels (a circle's centroid), the parts green traces on PHOTO panels outline, and the parts notes name are the round's asked parts, and nothing near them. Keep the list, and the user's words for each item.
- **Step 5 (fix):** a settled part changes only when this round's markup asks for it. If a fix forces it, say so in the report and ask.
- **Step 6 (check):** after `diff_signature`, check the settled list (below). Then save the state as above and snap: `chimera vmc snap <project> --dir renders/vmc --asked "<the items, the user's words>" --asked-parts <asked parts> --note -` (your item list on standard input), plus `--markup` from `vmc_markup.py` only when the state is saved in the main panel's pose. Exit 3: a settled part broke. Put it back (rebuild, save, snap again with no `--asked`, `--asked-parts` or `--markup`) or ask the user, before step 7.
- **Step 7 (send):** add the memory to the report's Checks line: "visual memory round 6: 2 changes measured, both asked; nothing settled broke."

**The signature check's baseline is the settled list.** `sig_before` proves this round changed only what you
meant to change; the settled list proves you didn't mean to change what the user already accepted. Run this after
`diff_signature`, in the live session:

```python
import json
import mm_checks as K
d = K.diff_signature(K.load_signature('/abs/path/renders/compare/round06/sig_before.json'), K.signature())
settled = {s['part']: s for s in json.load(open('/abs/path/renders/vmc/settled.json'))['settled']}
asked = {'Boom_Body', 'Hose_Aux_L', 'Hose_Aux_R'}    # this round's asked parts, from step 4
for name in sorted((set(d['changed']) | set(d['removed'])) & set(settled) - asked):
    s = settled[name]
    print('%s is settled (round %d, "%s") and changed unasked: put it back, or ask.' % (name, s['since'], s['request']))
```

Both are taken at rest, so posing never trips it. The snap checks more than the signature can (vertices moved in
place, a modifier's width, a repaint): its exit code 3 is the last word.
