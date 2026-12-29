# Property tests

`properties_test.go` makes random inputs and checks a rule for each one. The npm package has the same rules in `test/properties-*.test.ts`.

- A byte slice makes all the choices (`choices`). A seeded random slice gives the run in CI. The same function is also a native fuzz target, for example `go test -fuzz=FuzzPropertyRows`. So the module needs no other module.
- The seed is 20261228. `PROPERTY_SEED` sets another seed, and `PROPERTY_FACTOR=10` makes 10 times more runs.
- A property is only useful when a fault in the code makes it fail. Before you add one, put a fault in the code and run it.
- The text readers keep a stream in a file and read that file in blocks of 65,536 bytes (`textBlockBytes`). Small blocks of the input stream do not cut a tag in the parser. A filler in the table moves the end of a read block into the rows.
- After an error, the number of rows that came before it can be different for another block size. The code of the error is always the same.
- A test that needs two different results of random runs goes on until it has both, with a time limit. A fixed time is not enough on a slow computer.
