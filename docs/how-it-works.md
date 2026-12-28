# How it works

## From columns to questions

| Column | Question |
| --- | --- |
| enum, `CHECK (x IN (...))`, MySQL `ENUM` | one tick box for each choice |
| boolean, `TINYINT(1)` | yes or no |
| integer, decimal | a column of circles for each digit |
| date, time, timestamp | the day, month, year, hour and minute in circles |
| short text | one line |
| long text | several lines |
| serial, identity, default of now | left out, unless named with `--ask` |
| a UUID or text key called `id` | left out, and filled in when the rows are written |
| binary, JSON, UUID, geometry | left out, unless `NOT NULL` |

SQLite has no types for dates or for yes and no. There a text column is taken
for a date when its name says so, as `filed_on`, `due_date` or `seen_at` do, and
an integer called `is_`, `has_` or `needs_` something, or one limited to 0 and 1,
becomes yes or no, kept as 1 or 0.

`NOT NULL` puts a star on the question. A `BETWEEN` or a comparison in a `CHECK`
sets how many digits there are and what will be accepted.

`triplicate` reads the text of `CREATE TABLE` statements, so it never needs to
connect to a database. It understands what `pg_dump`, `sqlite3 .schema` and
`mysqldump` print. If it makes a poor question out of a column, edit the form.

## The page

- Four square targets in the corners say where the page is.
- A strip of 64 squares along the top holds the sheet number, the page number, a
  fingerprint of the form and a checksum. It also settles which way up the page
  is.
- Small squares down both sides show how the paper bends.

Sheet numbers are never reused. That is how the same sheet photographed twice is
noticed, and how the pages of a long form find each other.

## The photograph

1. Pixels much darker than their surroundings are taken as ink, so a shadow
   across the page does not matter.
2. The corner targets are found by their proportions, which hold at any angle.
3. The page is mapped flat, and the squares down the sides correct for curl.
4. Every box is then nudged into place on its own printed outline.
5. The part of each box that is covered in ink is measured against the paper
   just around it.

## When it asks a person

- Two boxes are marked. If all but one are blacked out, the one that is not
  blacked out is the answer.
- A mark is faint, or blurred.
- A digit is missing from the middle of a number.
- The date or the time does not exist, or a timestamp has only one of them.
- The number is outside the limits the database sets.
- There is handwriting.
- A required question is blank.

A sheet is held back until all its pages are photographed and its doubts are
settled. `triplicate spoil <form> <sheet>` sets aside one that was ruined.

## Numbers

Squares above the circles are for writing the number normally, which helps the
person filling it in and the person checking it. Only the circles are read. A
number may start at the left or line up on the right, and an empty decimal is
left off.

A column whose `CHECK` allows less than zero gets a box to mark for a minus. For
any other, add `"signed": true` to the question.

Times are on the 24 hour clock and carry no time zone. The database will take
them as being in its own.

## Scanned PDFs

`triplicate` takes the page pictures out of a PDF. It is not a general PDF
reader. It understands pages stored as JPEG or plain compressed pixels, which is
what scanners send in colour or grey. Black and white fax compression is refused
with a message that says what to change on the scanner.

## Fonts

With `--font`, the letters that are used are copied into the PDF, so it prints
the same anywhere. The font is needed only to print. Check that its licence
allows embedding.

## Files

| | |
| --- | --- |
| `intake.form.json` | the form, needed to read the photographs |
| `intake-000001.pdf` | the sheets, starting at that number |
| `intake.batch/` | what was read, with pictures of each answer |
