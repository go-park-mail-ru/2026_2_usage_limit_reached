package main

import (
	"fmt"
	"html"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

const (
	commonTerm = "perffrequent"
	rareTerm   = "perfrare"
	titleTerm  = "perftitle"
)

type post struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Status string `json:"status"`
}

// По номеру поста можно воспроизвести его независимо от остальных.
func makePost(seed uint64, number int) post {
	s := seed ^ (uint64(number)+1)*0x9e3779b97f4a7c15
	if s == 0 {
		s = 1 // gofakeit.New(0) использует случайный seed.
	}

	fake := gofakeit.New(s)
	// Сдвиг распределяет редкий термин между авторами.
	marker := (number%1000 + (number/1000)%1000) % 1000
	title := fmt.Sprintf("perf-%d-%d: %s", seed, number, fake.Sentence(5))
	if marker%20 == 0 {
		title += " " + titleTerm
	}

	paragraphs := []int{1, 3, 8}[number%3]
	var body strings.Builder

	for i := 0; i < paragraphs; i++ {
		body.WriteString("<p>")
		body.WriteString(html.EscapeString(fake.Sentence(30)))
		body.WriteString("</p>")
	}

	if marker%10 == 0 {
		body.WriteString("<p>" + commonTerm + "</p>")
	}

	if marker == 0 {
		body.WriteString("<p>" + rareTerm + "</p>")
	}

	return post{Title: title, Body: body.String(), Status: "published"}
}
