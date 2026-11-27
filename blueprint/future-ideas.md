# Future ideas

Ideas for after the current build plan. Nothing here is planned or specified
yet. To build one, run `/feature` with its description; it is then proposed as
a build-plan item for approval.

## Members can say they will attend a meeting

A member marks "I'll attend" (or not) on an upcoming meeting, so the club
knows who is coming before the day.

- Today only admins record attendance, after the meeting, and that awards XP.
  An RSVP is a separate thing: an intention, not a confirmed attendance.
- Needs new stored data (a new table and migration) and member-facing routes.
- To decide: can a member change their answer, who can see the answers, and
  whether an RSVP has any link to XP.

## External scraping tool for getting book data

A tool outside the API that fetches book details (for example cover, synopsis,
page count, publication year) so admins do not type them by hand.

- Today a book stores only title and author, so this needs new columns.
- To decide: which source to use, whether that source allows scraping or
  offers a public API instead, how a fetched record is matched to a catalog
  book, and whether it runs on demand or in bulk.
