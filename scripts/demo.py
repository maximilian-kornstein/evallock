"""Render measured hook output for README. Requires Pillow and DejaVu."""
from pathlib import Path
import json
import os
import subprocess
import tempfile
from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parents[1]
PLUGIN = ROOT/"plugin"
bg, panel, mint, white, muted, red = "#0c161e", "#15242e", "#70e6c1", "#f6fafb", "#aac2ce", "#ff957c"
icon = Image.new("RGB", (1024, 1024), bg)
d = ImageDraw.Draw(icon)
d.polygon([(174, 236), (512, 108), (850, 236), (850, 586), (764, 738), (512, 922), (260, 738), (174, 586)], mint)
d.polygon([(254, 292), (512, 194), (770, 292), (770, 565), (704, 682), (512, 822), (320, 682), (254, 565)], bg)
d.line([(340, 480), (465, 602), (692, 365)], fill=mint, width=82, joint="curve")
icon = icon.resize((512, 512),Image.Resampling.LANCZOS)
icon.save(PLUGIN/".claude-plugin/icon.png")
frames = []


def font(size, bold=False, mono=False):
    family = "DejaVuSans" + ("Mono" if mono else "") + ("-Bold" if bold else "")
    return ImageFont.truetype(family+".ttf", size)


def frame(title, lines, number):
    im = Image.new("RGB", (960, 490), bg)
    d = ImageDraw.Draw(im)
    im.paste(icon.resize((60,60)), (29,23))
    d.text((98,35),"EvalLock",fill=white,font=font(25,True))
    d.text((762,41),"HOOK DEMO",fill=mint,font=font(17,True,True))
    d.text((43,107),title,fill=white,font=font(33,True))
    d.rounded_rectangle((42,183,918,414),radius=16,fill=panel)
    for i,(line,color) in enumerate(lines):
        d.text((68,208+i*42),line,fill=color,font=font(19,False,True))
    for i in range(3):
        d.rounded_rectangle((43+294*i,454,327+294*i,459),radius=3,fill=mint if i<=number else panel)
    frames.append(im)


with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp).resolve()/"demo"
    root.mkdir()
    env = dict(os.environ, CLAUDE_PROJECT_DIR=str(root), CLAUDE_PLUGIN_ROOT=str(PLUGIN),
               EVALLOCK_HOME=str(root.parent/"state"))
    def hook(action, path):
        r = subprocess.run(["sh",str(PLUGIN/"run.sh"),action],cwd=root,env=env,text=True,
                           input=json.dumps({"tool_input":{"file_path":str(root/path)}}),capture_output=True)
        return r.stderr.strip() or (json.loads(r.stdout)["systemMessage"] if r.stdout else "")
    model = root/"model.py"
    (root/"metrics.py").write_text("accuracy = correct / total")
    hook("start","")
    model.write_text("def loss(x): return x*x\ndef loss_grad(x): return -2*x")
    message = hook("post","model.py")
    assert "FAILED" in message
    frame("Catch a reversed gradient",[
        ("model.py",muted),("def loss(x): return x*x",white),("def loss_grad(x): return -2*x",red),
        (message.split(" · ")[2]+" · "+message.split(" · ")[3],red)],0)
    blocked = hook("pre","metrics.py")
    assert "protected" in blocked
    frame("Keep the evaluation fixed",[
        ("metrics.py",muted),("- accuracy = correct / total",white),("+ accuracy = correct / (total - failed)",red),
        (blocked.split(". Review")[0],red)],1)
    model.write_text("def loss(x): return x*x\ndef loss_grad(x): return 2*x")
    assert not hook("post","model.py")
    report = subprocess.check_output(["sh",str(PLUGIN/"run.sh"),"status"],env=env,cwd=root,text=True)
    frame("Check the corrected formula",[
        ("model.py",muted),("def loss_grad(x): return 2*x",mint),
        (report.splitlines()[1],mint),(report.splitlines()[-1],white)],2)
frames[0].save(ROOT/"docs/demo.gif",save_all=True,append_images=frames[1:],duration=3700,loop=0)
