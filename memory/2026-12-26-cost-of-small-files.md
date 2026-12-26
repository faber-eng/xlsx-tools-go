# Cost of small files

Date: 2026-12-26. The owner accepted the cost of small new files for v0.21.0.

- **Limit.** Each release is compared with v0.19.1. The limit is 4% more processor time. Only the owner can accept more or move the base.
- **Accepted.** An export of 2,000 rows to a new file uses about 10 to 11% more processor time than v0.19.1. That is about 1.2 ms for each `.xlsx` file and 0.2 ms for each CSV file. The 4% limit stays for everything else.
- **Cause.** The cost came with the safe file writing in v0.20.0. The `.ods` reader adds nothing that we can measure. An export to a stream shows no cost, but up to about 5% is not excluded.
- **Replaced files.** The replacement of a small CSV file, and the small conversions to and from CSV, use 31 to 42% more processor time than v0.19.1. This cost came with v0.20.0, because the library waits until the new file is on the disk. v0.21.0 makes the same file calls as v0.20.3.
- **What does not help.** One lookup of a path costs about as much as 32. A version with 2 more calls in place of 5 was not faster. The garbage collector and the threads are not the main cause. The exact cause is not found.
- **Do not trust one binary.** Programs of the same code with a different order of the functions differ by up to about 10%. Measure with some values of `-ldflags=-randlayout=N`, in a random order.
- **Next.** Try to make this cost smaller in the speed work before 1.0.0. Do not remove the safe file writing for it.
