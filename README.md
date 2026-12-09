<h1 align="center">Most Followed GitHub Users (API)</h1>
<p align="center">
  Returns a list of the top 50 most followed GitHub users in a particular country
</p>
<p align="center">
  <img src="https://img.shields.io/static/v1?logo=go&label=&message=go&&color=333&style=for-the-badge" alt="go" />
  <img src="https://img.shields.io/static/v1?logo=github&label=&message=github&&color=333&style=for-the-badge" alt="github" />
</p>
<p align="center">
  <img src="https://user-images.githubusercontent.com/36763164/232241911-c0771365-225c-49fc-b22a-8351b54336b9.png" width="500px" />
</p>

## Getting Started

Requires Go 1.26 or later.

1. Clone the repository
1. Set the [required environment variables](#environment-variables)
1. Run the server with `go run .` (or build it with `go build -o main .` and run `./main`)

The server listens on `PORT` (default `8080`).

```bash
curl "http://localhost:8080/most_followed_users?country=egypt"
```

Run the tests with `go test ./...`. A `Dockerfile` is included for container deployments.

## API

### `GET /most_followed_users?country=<country>`

Returns up to 50 users whose GitHub profile location matches the country, ordered by follower count:

```json
[{ "name": "...", "login": "...", "bio": "...", "followers": { "totalCount": 123 } }]
```

- `country`: letters and spaces, case-insensitive (e.g. `egypt`, `united states`).
- `400` for an invalid country name, `502` if GitHub cannot be reached. Errors are returned as `{ "message": "..." }`.
- Results are cached for 5 minutes; cached responses include `Served-From: Cache`.

### `GET /rank/<country>/<username>`

Returns a user's rank among the most followed users in a country, e.g. `{ "rank": "20th" }`, or `{ "rank": "not found" }` if they are not in the top 50. Usernames are case-insensitive.

Use it in a [Shields.io](https://shields.io/badges/dynamic-json-badge) badge:

```
https://img.shields.io/badge/dynamic/json?query=%24.rank&url=https://gh-most-followed-api.up.railway.app/rank/egypt/kerolloz
```

## Environment Variables

The project requires certain environment variables to be set in order to function properly. You can find a list of required variables in the `.env.example` file.

The project is flexible when it comes to loading the environment variables.
You can use any of the following ways to set the environment variables:

- Create a `.env` file in the root directory of the project and add your variables there. The project will automatically read these variables on startup.
- Set environment variables directly in your shell using the `export` command. For example, you could run `export GITHUB_API_TOKEN=your_token` to set the `GITHUB_API_TOKEN` variable. Note that this method will only set the variable for the current shell session.
- When running the compiled executable file, you can set environment variables inline like this: `GITHUB_API_TOKEN=your_token ./main`. This will set the `GITHUB_API_TOKEN` variable specifically for the execution of that command.

## Issues

If you encounter any issues with the project, please report them on the GitHub issue tracker.

## Contributing

If you would like to contribute to the project, please follow these steps:

1. Fork the repository
2. Create a new branch for your feature or bug fix
3. Make your changes and commit them
4. Push your changes to your forked repository
5. Open a pull request

<sup>Frontend repository: https://github.com/kerolloz/most-followed-github-users</sup>
