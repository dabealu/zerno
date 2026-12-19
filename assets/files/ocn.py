#!/usr/bin/env python3
"""Switch OpenCode TUIs with Ctrl+Z. Requires Python 3, fzf and opencode."""

import argparse
import os
import re
import shutil
import signal
import subprocess
import sys
import termios
from contextlib import contextmanager, suppress
from pathlib import Path


ROOT = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "opencode"
NAME = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9._-]*")


def namespaces():
    return sorted(
        p.name for p in ROOT.iterdir()
        if NAME.fullmatch(p.name) and not p.is_symlink()
        and (p / "tui").is_dir() and not (p / "tui").is_symlink()
    )


def create(name):
    if not NAME.fullmatch(name):
        raise ValueError("Start with a letter or digit. Use letters, digits, '.', '_' or '-'.")
    folder = ROOT / name
    if folder.is_symlink() or (folder.exists() and any(folder.iterdir())):
        raise ValueError(f"{name} already exists or is in use by OpenCode.")
    (folder / "tui").mkdir(parents=True)


def pick(jobs, current, message, no_input):
    names = namespaces()
    rows = "".join(f"{'●' if name in jobs else '○'} {name}\n" for name in names)
    header = "OpenCode namespaces\nn new   d delete   q/esc quit"
    if message:
        header += "\n" + message
    args = ["fzf", "--layout=reverse", "--no-info", "--header", header,
            "--expect=n,d", "--bind=q:abort,esc:abort,j:down,k:up"]
    if no_input:
        args.append("--no-input")
        if current in names:
            args.append(f"--bind=load:pos({names.index(current) + 1})")
    else:  # fzf before 0.59, including Linux distribution packages.
        args.extend(["--disabled", "--prompt=", "--bind=change:clear-query", "--header-first"])
    env = dict(os.environ, FZF_DEFAULT_OPTS="", FZF_DEFAULT_OPTS_FILE="")
    result = subprocess.run(args, input=rows, stdout=subprocess.PIPE, text=True, env=env)
    if result.returncode not in (0, 1, 130):
        raise SystemExit("ocn: fzf failed")
    lines = result.stdout.splitlines()
    if not lines or result.returncode == 130:
        return "quit", None
    return lines[0], lines[1][2:] if len(lines) > 1 else None


def start(name):
    pid = os.fork()
    if pid:
        return pid
    try:
        # Ctrl+Z stops the entire foreground process group, so give OC its own.
        os.setpgrp()
        os.tcsetpgrp(0, os.getpgrp())
        signal.signal(signal.SIGTTOU, signal.SIG_DFL)
        signal.signal(signal.SIGPIPE, signal.SIG_DFL)
        os.environ["OPENCODE_TUI_CHANNEL"] = name
        os.execlp("opencode", "opencode")
    except OSError as exc:
        print(f"ocn: {exc}", file=sys.stderr, flush=True)
    os._exit(127)


@contextmanager
def terminal():
    modes = termios.tcgetattr(0)
    try:
        yield
    finally:
        os.tcsetpgrp(0, os.getpgrp())
        termios.tcsetattr(0, termios.TCSADRAIN, modes)


def foreground(name, jobs):
    with terminal():
        if name in jobs:
            pid = jobs[name]
            os.tcsetpgrp(0, pid)
            os.killpg(pid, signal.SIGCONT)
        else:
            pid = jobs[name] = start(name)
        _, status = os.waitpid(pid, os.WUNTRACED)
        if not os.WIFSTOPPED(status):
            del jobs[name]
            if status:
                return f"{name}: OpenCode exited with status {os.waitstatus_to_exitcode(status)}"

def close(pid):
    # The renderer needs the foreground terminal even to finish shutting down.
    def timeout(*_):
        with suppress(ProcessLookupError):
            os.killpg(pid, signal.SIGKILL)

    with terminal():
        previous = signal.signal(signal.SIGALRM, timeout)
        try:
            signal.alarm(3)
            with suppress(ProcessLookupError):
                os.tcsetpgrp(0, pid)
                os.killpg(pid, signal.SIGHUP)
                os.killpg(pid, signal.SIGCONT)
            os.waitpid(pid, 0)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)


def delete(name, jobs):
    if input(f"Delete TUI state for {name}? Conversations are kept. [y/N] ").lower() != "y":
        return
    if name in jobs:
        close(jobs.pop(name))
    if name not in namespaces():
        return
    folder = ROOT / name
    shutil.rmtree(folder / "tui")
    for path in (folder / "locks", folder):
        with suppress(OSError):
            path.rmdir()  # Only remove empty directories.


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("namespace", nargs="?", help="open or create this namespace directly")
    requested = parser.parse_args().namespace
    if not sys.stdin.isatty() or not sys.stdout.isatty() or os.tcgetpgrp(0) != os.getpgrp():
        parser.error("run ocn in a foreground terminal")
    for tool in ("opencode", "fzf"):
        if not shutil.which(tool):
            parser.error(f"{tool} is not on PATH")
    ROOT.mkdir(parents=True, exist_ok=True)
    no_input = b"--no-input" in subprocess.check_output(["fzf", "--help"])
    signal.signal(signal.SIGTTOU, signal.SIG_IGN)
    jobs = {}
    current = message = None
    try:
        if requested:
            if requested not in namespaces():
                create(requested)
            current = requested
            message = foreground(current, jobs)
        while True:
            action, name = pick(jobs, current, message, no_input)
            message = None
            if action == "quit":
                break
            try:
                if action == "n":
                    name = input("New namespace: ").strip()
                    if name:
                        create(name)
                elif action == "d" and name:
                    delete(name, jobs)
                    continue
                if name:
                    current = name
                    message = foreground(name, jobs)
            except (ValueError, OSError) as exc:
                message = str(exc)
            except KeyboardInterrupt:
                print()
    finally:
        for pid in jobs.values():
            close(pid)


if __name__ == "__main__":
    try:
        main()
    except (KeyboardInterrupt, EOFError):
        pass
    except (ValueError, OSError) as exc:
        sys.exit(f"ocn: {exc}")

