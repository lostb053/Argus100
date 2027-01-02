# What the agent needs

Processor use on this page is a share of **one thread**. The PC has 12 of them, so 1% here is under 0.1% of that PC. Memory is what Task Manager calls the working set.

## Version 1.7.10

Measured on 2 January 2027, for three minutes each, with a sample every five seconds.

| | Version | Processor, average | Processor, peak | Memory |
|---|---|---|---|---|
| Agent, window closed | 1.7.9 | 0.54% | 4.4% | 57 MB |
| Agent, window open | 1.7.9 | 15.8% | 25% | 66 MB |
| Agent, window open | **1.7.10** | **2.0%** | **7.2%** | 47 MB |
| The window itself | 1.7.9 | 2.2% | not noted | 75 MB |
| The window itself | **1.7.10** | **2.1%** | not noted | 69 MB |

With the window open, agent and window of 1.7.10 together take about 4% of one thread, or 0.3% of the whole PC.

- **Why 1.7.9 took more:** the open window asks for the services every five seconds, and each time the agent counted a month of checks again to work out the uptimes. Since 1.7.10 it keeps one sum for each day and never counts a finished day twice.
- **Memory varies by a few MB from run to run**, so the differences between the two versions say little.
- **Not measured:** 1.7.10 with its window closed. The change is about what the open window asks for, so 1.7.9 is the nearest figure for that.

### The PC

| | |
|---|---|
| Processor | AMD Ryzen 5 4600H, 6 cores with 12 threads, 3.0 GHz base speed |
| Memory | 32 GB |
| System | Windows 11 Pro |

**The processor was probably running slowly.** Windows was set to save power, and shortly after the tests the processor ran at about 1.4 GHz. The speed during the tests wasn't recorded. The same work takes a larger share of a slow thread, so expect lower percentages at full speed.

## Earlier versions

Version 1.1 was measured more closely, on 22 December 2026 on a Windows 11 PC with 12 threads. It was watching itself, a Linux server over SSH, 17 services and the PC's Docker containers.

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
