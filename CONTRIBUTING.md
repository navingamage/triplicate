# Contributing

Bug reports, badly read photographs and fixes are all welcome.

```bash
git clone https://github.com/navingamage/triplicate && cd triplicate
make test
make demo
```

There are no dependencies beyond Go's standard library, and it should stay that
way. The people this is for may have to build it on a machine with no network.

## Where things are

| | |
|---|---|
| `internal/schema` | reads `CREATE TABLE` out of a dump |
| `internal/sheet` | turns columns into questions and lays out the page |
| `internal/pdf` | writes the form, embeds fonts, and takes pages out of scanned PDFs |
| `internal/scan` | finds the page in a photograph and reads the marks |
| `internal/simulate` | fills in and photographs forms that do not exist, for the tests |
| `internal/batch` | keeps what was read and writes the rows |
| `internal/review` | the page where a person settles the doubts |

## Two rules

**Never be sure and wrong.** A wrong value given as certain goes into somebody's
record and nobody looks again. Asking costs a few seconds. When you change how
marks are read, run the long test and expect no mistakes:

```bash
TRIPLICATE_TRIALS=900 go test -run NoSilent -v ./internal/scan    # about a minute
```

**Never move the boxes on a form that exists.** People may have a drawer full of
paper. A form is known by a fingerprint of its file, and anything that changes
the layout has to change that fingerprint. New settings go in as optional fields
that are left out of the file when they are not used.

## A photograph that was read badly

Please send one of a sheet filled in with made-up answers, never a real one,
together with the form file.
