package main

import (
	"fmt"
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
)

const (
	euroRate   = 100.0
	dollarRate = 90.0
)

type PageData struct {
	Amount       string
	Direction    string
	Result       string
	Error        string
	ShowForm     bool
	ShowQuestion bool
	Finished     bool
}

func convert(amount float64, direction string) (float64, string) {
	switch direction {
	case "RUB-EUR":
		return amount / euroRate, "EUR"
	case "RUB-USD":
		return amount / dollarRate, "USD"
	case "EUR-RUB":
		return amount * euroRate, "RUB"
	case "USD-RUB":
		return amount * dollarRate, "RUB"
	}

	return 0, ""
}

func home(w http.ResponseWriter, r *http.Request) {
	tmpl := template.Must(template.ParseFiles("templates/index.html"))

	data := PageData{
		ShowForm: true,
	}

	if r.Method == http.MethodPost {
		r.ParseForm()

		action := r.FormValue("action")

		if action == "again" {
			data.ShowForm = true
		} else if action == "exit" {
			data.Finished = true
		} else if action == "convert" {
			data.Amount = strings.TrimSpace(r.FormValue("amount"))
			data.Direction = r.FormValue("direction")

			amount, err := strconv.ParseFloat(data.Amount, 64)

			if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
				data.Error = "Введите корректное число!"
				data.ShowForm = true
			} else if amount < 0 {
				data.Error = "Число не может быть отрицательным!"
				data.ShowForm = true
			} else {
				result, currency := convert(amount, data.Direction)

				if currency == "" {
					data.Error = "Выберите правильное направление конвертации!"
					data.ShowForm = true
				} else {
					data.Result = fmt.Sprintf("%.2f %s", result, currency)
					data.ShowQuestion = true
				}
			}
		}
	}

	tmpl.Execute(w, data)
}

func main() {
	http.HandleFunc("/", home)

	fmt.Println("Сервер запущен: http://localhost:8080")

	http.ListenAndServe(":8080", nil)
}
