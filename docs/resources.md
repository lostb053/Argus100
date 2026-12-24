# What the agent needs

Measured on 22 December 2026 with a build of 1.1 on a Windows 11 PC with 12 threads, watching itself, a Linux server over SSH, 17 services and the PC's Docker containers. Processor use is of **one core**: 1% of a core is under 0.1% of that PC.

| | Processor | Memory in use |
|---|---|---|
| Agent, average of five quiet minutes | 0.86% (0.34% itself, the rest helpers) | 112 MB |
| First minute, while it starts | 4.6% (2.8 s of work) | 111 MB |
| Two minutes of everything, back to back\* | 47% | 124 MB at most |
| Window, only while it is open | about 1.4% | 21 to 28 MB of its own |

\* 126 rounds of every report, the page and a full backup, with the window opened now and then. Memory rose by 8 MB and then stayed level. The slowest answers were the backup (0.6 s) and the status (0.1 s).

- **Memory in use** is what Task Manager's working set shows. About 77 MB of it is the agent's own; the rest is parts of the program and of Windows that can be given back when memory is short.
- **Helpers** are Docker's own program, started once a minute to list containers, and `smartctl`, started every half hour for the drives. Without Docker switched on, the average is close to the 0.34%.
- **Disk:** about 0.15 MB written a minute, some 210 MB a day. The program is 32 MB. The window unpacks to about 40 MB.
- **A server read over SSH** spends about 13 ms of processor time every 30 seconds on it, which is 0.04% of a core, and about 40 ms once a minute for the list of failed units. Listing its containers comes on top and was not measured.
- **Not measured:** network traffic, a Linux agent over a long time, and memory after days of running.

Version 1.2 needs about the same. On 23 December 2026 it ran on that PC next to 1.1, with the same settings and fixes switched on. Over the same two minutes it took 0.29% of a core itself, against 0.46%, and had 101 MB in use, against 99 MB. It had been running for only eight minutes and showed no icon.

Version 1.3 took 0.40% of a core over two minutes on 24 December 2026, shortly after it started, against 0.17% to 0.27% for 1.2, which had been running for four hours with fixes switched off. It had 117 MB in use, 83 MB of that its own; 1.2 had 62 MB, and 86 MB of its own.

Every CI run prints what a fresh agent uses on Linux and Windows, in the jobs "agent installs (Linux)" and "installer".
