# Project Plan

> One of the two planning docs you provide. Use as much detail as the project
> needs, including rationale, constraints, examples, edge cases, and explicit
> exclusions that should guide later feature work. Draft it directly, develop it
> through any AI conversation, or optionally run `/discovery` for a guided deep
> planning session. The content is always yours to direct. When it is filled in,
> run `/overview` to generate the project overview from this plus `build-plan.md`.

## 1. Problem - What problem are we solving?

Problem: the club’s activity has no single home, such as what we read, what’s next, who came, and where the book file is
Main purpose: one backend that records books, proposals, votes, meetings, and attendance, and serves the book files
Fun layer: XP and levels that reward showing up and proposing books
Second purpose: a practice ground for SOLID, design patterns, SQL, and concurrency in Go
Scope: API and database only, with no UI in this project
Design constraint: endpoints simple and readable enough that a UI can be built later without asking how they work.

## 2. Users - Who is this for?

Members: your friends in the club, who view the library, propose, vote, comment, rate, download, and see their profile
Admins: members with extra powers, who pick the next book, upload files, create meetings, confirm attendance, and manage users
Future UI developer: you or whoever builds the frontend, the direct consumer of the API in this project
Not for: other clubs or the general public

## 3. Features - What does the MVP need?

Members

Accounts: sign up, log in, log out
Profile: meetings attended, XP, and level
Library: list books by status (proposed, currently reading, already read)
Book page: details, comments, and average rating
Proposals: recommend a book for the club
Voting: vote or unvote on any proposed book
Comments: add, edit, and delete your own
Ratings: score a book from 1 to 10
Download: get the book file

Admins

Pick the next book: move a proposal to currently reading
Finish a book: mark it as already read
Add a book directly: for books nobody proposed
Files: upload the book file
Meetings: create and edit meetings for the current book
Attendance: confirm or un-confirm who came
Users: remove members, grant or revoke admin

System

XP: awarded automatically for proposals and confirmed attendance
API docs: a readable endpoint reference for the future UI

Not in the MVP

UI, reminders, more XP rules, native mobile

## 4. Data - What are we storing?

In PostgreSQL

Users: email, password hash, display name, admin flag, removal date
Books: title and author, the club’s catalog
Book files: format, size, and the storage path of each file
Proposals: who recommended which book, a short pitch, and its status
Votes: which member voted for which proposal
Club readings: the start and end dates of each book the club reads
Meetings: date, time, and place, tied to a reading
Attendances: who came to which meeting, and which admin confirmed it
Comments: text a member wrote about a book
Ratings: a member’s 1 to 10 score for a book
XP events: every point given or reversed, and why
Sessions: one row per login; only a hash of the token is stored; deleted on logout

In Supabase Storage

The book files themselves: epub, pdf, or mobi

Calculated, not stored

Total XP and level: summed from XP events
Vote counts: counted from votes
Average rating: averaged from ratings

Not stored

Plain-text passwords, reading progress, books read per member

## 5. Tech - What stack are we using?

Language: Go
Database: PostgreSQL
Hosting: Render, for the API server
File storage: Supabase Storage, for the book files
API style: JSON over HTTP, under /v1
Router: Go’s standard net/http, or chi if you want middleware helpers
Database access: pgx driver with sqlc, so you write real SQL and get typed Go code
Migrations: goose, with schema.sql as the first migration
Auth: email and password (bcrypt; any non-empty password up to 72 bytes, no strength rules). Login returns a random session token sent as `Authorization: Bearer <token>`. No expiry: valid until logout. A removed member’s tokens stop working immediately.
API docs: an OpenAPI file, the readable endpoint reference for the future UI
Tests: Go’s built-in testing, run against a real Postgres
Local setup: Docker Compose with Postgres
CI: GitHub Actions running tests on each push

## 6. Deployment - Where and how will this ship?
Where

API server: Render web service
Database: PostgreSQL, on Render (paid) or Supabase, still to decide
Book files: Supabase Storage, in a private bucket
Code: GitHub repository
URL: Render’s default address to start, with a custom domain later if wanted

How

Trigger: push to main, and Render builds and deploys automatically
Gate: GitHub Actions runs the tests first, and a failing test blocks the merge
Build: a Dockerfile, so local and production run the same thing
Migrations: goose runs at startup, before the server accepts requests
Health check: a /healthz endpoint that Render pings to confirm the deploy worked
Rollback: redeploy the previous commit

Environments

Local: Docker Compose with the API and Postgres
Production: Render
No staging: not worth it for a friends’ project

Configuration

Secrets: database URL and Supabase keys
Location: Render environment variables, never in the repository
Local: a .env file that git ignores, with a .env.example committed

Operations

Logs: structured JSON to stdout, read in Render’s dashboard
Backups: a scheduled database dump, or the provider’s own backups if the plan includes them
CORS: allow only the future UI’s address

First admin

Bootstrap: a one-time command or seed that makes your account an admin