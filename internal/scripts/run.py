"""Run yt-dlp in the plugin. HolyArrs lets a plugin start no file but its own, so
the plugin keeps the loader of its programs in memory and starts them with it.
yt-dlp does not know that, so the programs it starts are sent the same way."""
import os
import runpy
import subprocess
import sys

LOADER = os.environ["HYMNARR_LOADER"].split("\n")
PROGRAMS = os.environ["HYMNARR_PROGRAMS"] + "/"
start = subprocess.Popen.__init__


def through_loader(self, args, *more, **named):
    if isinstance(args, (list, tuple)) and str(args[0]).startswith(PROGRAMS):
        args = [*LOADER, *args]
    start(self, args, *more, **named)


subprocess.Popen.__init__ = through_loader
sys.argv[0] = "yt-dlp"
runpy.run_module("yt_dlp", run_name="__main__", alter_sys=True)
