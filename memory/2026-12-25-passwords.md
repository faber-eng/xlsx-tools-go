# Files with a password

Date: 2026-12-25. Port of the npm package, same codes and limits.

## Decisions

- **Decrypt at read.** `encryptedSource` is an `io.ReaderAt` over the `EncryptedPackage` stream. The zip reader uses it as it uses a file. No decrypted byte goes to the disk.
- **Integrity before the first row.** For agile encryption, the open verifies the HMAC of the whole stream. It keeps 16 bytes of SHA-256 for each block of 64 KiB. Each later read verifies the whole block before it decrypts. A file that changes after the open gives `CodeBadZip`, not changed data.
- **Four slots.** `ReadAt` is safe for calls at the same time. Each slot holds one checked block of 64 KiB and a lock. Plain bytes go to the buffer of the caller. Only a part of a segment uses the plain scratch of 4,096 bytes.
- **No check value.** Standard encryption (Excel 2007) and RC4 `.xls` files have none.
- **The fixed password of Excel** comes after the password of the user. The reader uses it only up to 100,000 key rounds. A hostile file cannot make the reader pay 1,000,000 rounds two times.
- **The password is not kept.** A template removes it from its limits after the open. A workbook keeps the keys until `Close`.
- **Templates** read the decrypted source also for the raw copy of entries. The output has no password.

## Differences from the npm package

- The option is `WithPassword`, so the message of `CodeEncrypted` names it.
- A conversion needs no `sourcePassword` option. `Open` holds `WithPassword`. `Writer.Password` sets the password of the output.
- A lone surrogate cannot be in a Go string. Text that is not valid UTF-8 is the matching plain error.
- The key derivation does not stop at a `Close`, because the open call returns only after it.

## Writer

- **Same bytes as npm.** The random values come in one order: spool key, package key, key salt, password salt, verifier, HMAC key. `TestAnEncryptedFileHasTheBytesOfTheNpmPackage` compares the hashes. `Options.random` and `Options.maxSealedBytes` are for tests only.
- **The sink is below the zip writer.** `encryptedSink` encrypts each block of 64 KiB into a temporary file. `seal` writes the compound file in `Close`. No package stays in memory.
- **The keys come at the start.** `NewWriter` derives them, so the writer does not keep the password. A bad password fails before the output opens.
- **Empty means none.** A Go string has no unset value. The command line refuses an empty output variable.
- **Picture and drawing files** use AES-256-CTR with a new start value for each item. A failed item must not give its start value to the next one.
- **Abort during Close.** `dispose` uses `TryLock`, so an `Abort` from the `Write` of the output cannot deadlock. The goroutine that holds the lock removes the file.
- **Go cannot clear the expanded AES keys.** It clears the raw key bytes and drops the references.
- **LazyFile.** With a password, a conversion opens the output file only at the end.

## Traps

- `crypto/md5` and `crypto/rc4` return errors in the FIPS 140-only mode. Do not call `md5.Sum` there, because it panics.
- The record header of an `.xls` file is not encrypted, but it uses the key stream.
- Do not decrypt in the buffer that `readStream` gives: it can be the cached mini stream.
