---
name: setup
description: Set up, check, update or repair a T3OS machine. Setting one up erases that PC, so only when the user asks.
---

# Set up or look after a T3OS machine

T3OS turns a spare x86-64 PC into a headless Ubuntu machine for coding agents. It is alpha software from https://github.com/pingdotgg/t3os. Its own documents are current; this guide only points to them.

## Set one up

**The installation erases the PC.** Start only when the user asked for it and named the PC. Follow the project's playbook, which shows the user a plan and waits for their "go":

https://github.com/pingdotgg/t3os/blob/main/setup/PLAYBOOK.md

The user needs a spare PC with 8 GB of RAM and 128 GB of disk, and a USB drive, which is erased too. T3OS does not run on a Mac with an Apple chip, on ARM, or inside WSL.

Afterwards, tell the agents on this machine about it. List every machine, because this replaces the old value:

```sh
ctxferry plugin set t3os hosts="<ssh-name>, <other-ssh-name>"
```

The setting stays on this device. Run it on each machine that should use the box.

## Check or repair one

```sh
ssh <box> t3os info            # version, updates, hardware
ssh <box> t3os doctor          # changes nothing
ssh <box> t3os guide catches   # known problems and what to do
```

## Update one

`ssh <box> t3os update` prints what a newer release changes and how to apply it. Apply it only after the user says yes. Never use the USB stick to update: it erases the PC again.
