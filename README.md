# triplicate

Keeps the front desk working when the computers are down.

When a clinic, shelter or relief centre loses its system, people do not stop
arriving. Staff write on whatever paper is nearby. Days later somebody types it
all in, from notes that never asked the right questions, and some of it never
arrives.

`triplicate` reads your database table and prints a paper form for it. People
fill it in with a pen. Afterwards you photograph the sheets with a phone, and
`triplicate` turns them back into rows for the same table.

<img src="docs/photo.jpg" width="360" alt="A made-up intake form filled in by hand and photographed upside down, in shadow, on a wooden desk">

```
$ triplicate read intake.form.json photo-*.jpg
✓ photo-1.jpg  sheet 000001 page 1
✓ photo-2.jpg  sheet 000002 page 1
✓ photo-3.jpg  sheet 000003 page 1

  sheet 000001
    Full name: handwriting to type
    Phone: handwriting to type

  sheet 000002
    Full name: handwriting to type
    Notes: handwriting to type

  sheet 000003
    Full name: handwriting to type
    Bed: more than one box is marked

0 ready, 3 waiting, 0 already exported
next: triplicate review intake.form.json
```

## Install

```bash
go install github.com/navingamage/triplicate/cmd/triplicate@latest
```

Go 1.26 or newer. There are no other dependencies, no account and no network.
Everything stays on the machine.

## Before

Do this while the computers still work, and put the paper in a drawer.

```bash
pg_dump --schema-only mydb > schema.sql     # or sqlite3 my.db .schema, or mysqldump --no-data
triplicate form schema.sql --table intake
triplicate print intake.form.json --copies 200
```

`form` turns each column into a question. A `CHECK (bed IN (...))` or an enum
becomes tick boxes, a boolean becomes yes or no, numbers and dates become grids
of circles, and text becomes lines to write on. Columns the database fills in by
itself are left out, and so are types like JSON.

Open `intake.form.json` to change the labels, the order or what is asked. Then
print it, and keep the file. **The photographs cannot be read without the exact
form they were printed from.** Print at actual size, on letter paper or with
`--paper a4`.

## After

```bash
triplicate read intake.form.json photos/*.jpg
triplicate review intake.form.json
triplicate export intake.form.json | psql -v ON_ERROR_STOP=1 mydb
```

A photograph may be crooked, upside down, in shadow or of a page that does not
lie flat. All four corner squares have to be in it. JPEG and PNG are read
everywhere, and an iPhone's HEIC on a Mac.

`review` opens a page on your own machine that shows each doubtful answer next
to a picture of what was written, for a person to type or settle.

`export` writes SQL for Postgres and SQLite, `--mysql` for MySQL, or `--csv`.
Each sheet is exported once, so running it twice cannot enter somebody twice. If
the database refused the rows, use `--again`.

## What it will not do

It does not read handwriting. Names and notes are cut out of the photograph and
put in front of a person. Software that guesses at a name or a medicine is wrong
some of the time and does not know when.

For the marks it does read, a wrong answer given as certain is the mistake that
matters, because nobody will look again. When in doubt it asks. The tests fill in
forms at random, photograph them badly and allow no wrong answers. Over 900 of
those photographs it gave 5,326 right answers, passed 68 to a person and got none
wrong. They were simulated, so try it with your own printer and phones before
you rely on it.

A table made only of tick boxes, numbers and dates needs almost no typing.
[How it works](docs/how-it-works.md) has the details.

## Try it

```bash
triplicate demo
```

This makes a form, fills in three sheets, photographs them on a desk that does
not exist, and leaves you at `review`.

## Looking after the sheets

The batch folder holds what people told you, including pictures of it. It is
readable only by your own account. Delete it, the photographs and the paper when
the rows are safely in the database, the way you would treat any other record.

## Licence

MIT
