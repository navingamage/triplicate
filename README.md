# triplicate

[![CI](https://github.com/navingamage/triplicate/actions/workflows/ci.yml/badge.svg)](https://github.com/navingamage/triplicate/actions/workflows/ci.yml)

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

Or take a ready-made program for macOS, Linux or Windows from
[Releases](https://github.com/navingamage/triplicate/releases). Put a copy on
the laptop that will be used in the outage: there may be no network to fetch it.

There are no other dependencies and there is no account.
Everything stays on the machine.

## Before

Do this while the computers still work, and put the paper in a drawer.

```bash
pg_dump --schema-only mydb > schema.sql     # or sqlite3 my.db .schema, or mysqldump --no-data
triplicate form schema.sql --table intake
triplicate print intake.form.json --copies 200
```

`form` turns each column into a question. A `CHECK (bed IN (...))` or an enum
becomes tick boxes, a boolean becomes yes or no, numbers, dates and times become
grids of circles, and text becomes lines to write on. Columns the database fills in by
itself are left out, and so are types like JSON.

**Look out for arrival times.** A column such as `arrived TIMESTAMP DEFAULT now()`
is one the database fills in, so after an outage every row would say the day it
was typed in. `form` points these out. Add `--ask arrived` to put the question
on the paper.

A key such as `id UUID PRIMARY KEY` gets a new value for every sheet. For columns
that are the same on every row, or that nobody should be asked about, use `fill`
in the form file:

```json
"fill": {"id": "{uuid}", "site_id": "north", "source": "paper sheet {sheet}"}
```

Open `intake.form.json` to change the labels, the order or what is asked. Then
print it, and keep the file. **The photographs cannot be read without the exact
form they were printed from.** Print at actual size, on letter paper or with
`--paper a4`. `print --sample` makes one page to try the printer with, and does
not use up a sheet number.

### In other languages

Labels, the title and the words that are always on the page can all be changed
in the form file:

```json
"title": "Запись посещения",
"words": {"yes": "Да", "no": "Нет", "date": "ДДММГГГГ", "sheet": "Лист"},
"fields": [{"column": "ward", "label": "Палата", "kind": "choice",
            "options": ["1", "2"], "labels": {"1": "Северная", "2": "Южная"}}]
```

Western European languages print as they are. For Greek, Cyrillic, Vietnamese,
Chinese and others, name a TrueType font that has the letters:
`print --font DejaVuSans.ttf`. Arabic, Hebrew, Hindi, Thai and other scripts
whose letters join or change order are refused for now, because they would come
out wrong. What people write on the paper can be in any language.

## After

```bash
triplicate read intake.form.json photos/       # a folder, some pictures or a scanned PDF
triplicate review intake.form.json --open
triplicate export intake.form.json | psql -v ON_ERROR_STOP=1 mydb
```

A photograph may be crooked, upside down, in shadow or of a page that does not
lie flat. All four corner squares have to be in it. JPEG, PNG and the PDFs that
office scanners make are read everywhere. An iPhone's HEIC is read on a Mac, or
where `heif-convert` or ImageMagick is installed.

`review` opens a page on your own machine that shows each doubtful answer next
to a picture of what was written, for a person to type or settle.

<img src="docs/review.png" width="560" alt="The review page. Beside a picture of a handwritten name is an empty box to type it in, and beside two marked beds is a list to choose one from">

`export` writes SQL for Postgres and SQLite, `--mysql` for MySQL, `--csv` or
`--json`. `status --json` says which sheets are ready, for a script to act on.
Each sheet is exported once, so running it twice cannot enter somebody twice. If
the database refused the rows, use `--again`.

## What it will not do

It does not read handwriting. Names and notes are cut out of the photograph and
put in front of a person. Software that guesses at a name or a medicine is wrong
some of the time and does not know when.

For the marks it does read, a wrong answer given as certain is the mistake that
matters, because nobody will look again. When in doubt it asks. The tests fill in
forms at random, photograph them badly and allow no wrong answers. Over 900 of
those photographs it gave 4,416 right answers, passed 66 to a person and got none
wrong. Three could not be read and had to be taken again. They were simulated, so try it with your own printer and phones before
you rely on it.

A table made only of tick boxes, numbers and dates needs almost no typing.
[How it works](docs/how-it-works.md) has the details.

## Try it

```bash
triplicate demo
```

This makes a form, fills in three sheets, photographs them on a desk that does
not exist, and leaves you at `review`.

## Taking part

[CONTRIBUTING.md](CONTRIBUTING.md) says where things are. The most useful thing
anyone can send is a photograph that was read badly, of a sheet filled in with
made-up answers.

## Looking after the sheets

The batch folder holds what people told you, including pictures of it. It is
readable only by your own account. Delete it, the photographs and the paper when
the rows are safely in the database, the way you would treat any other record.

## Licence

MIT
