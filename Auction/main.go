package main

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Информация об одной ставке.
type Bid struct {
	Name  string // Имя участника.
	Price int    // Сумма ставки.
}

// Информация об аукционе.
type Auction struct {
	Item         string    // Название товара.
	CurrentPrice int       // Текущая цена.
	LastBidder   string    // Последний участник, сделавший ставку.
	Bids         []Bid     // История ставок.
	Status       string    // Состояние аукциона.
	Deadline     time.Time // Время окончания торгов.
}

// Данные, которые передаются в HTML-шаблон.
type PageData struct {
	Current *Auction
	History []Auction
}

// Общие переменные для хранения аукционов.
var (
	currentAuction    *Auction
	completedAuctions []Auction
	auctionTimer      *time.Timer
	auctionMu         sync.Mutex // Защищает данные от одновременного изменения.
)

// Запуск сервера и подключение обработчиков страниц.
func main() {
	// Подключение папки со стилями CSS.
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	// Подключение обработчиков для разных действий.
	http.HandleFunc("/", mainPageHandler)
	http.HandleFunc("/create", createAuctionHandler)
	http.HandleFunc("/start", startAuctionHandler)
	http.HandleFunc("/bid", bidHandler)
	http.HandleFunc("/finish", finishAuctionHandler)
	http.HandleFunc("/delete", deleteAuctionHandler)

	fmt.Println("Сервер запущен: http://localhost:8080")

	// Запуск веб-сервера.
	err := http.ListenAndServe(":8080", nil)
	fmt.Println("Сервер остановлен:", err)
}

// Главная страница: отображает текущий аукцион и историю.
func mainPageHandler(w http.ResponseWriter, r *http.Request) {
	// Проверка метода запроса.
	if r.Method != http.MethodGet {
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	// Блокировка данных на время копирования.
	auctionMu.Lock()

	var current *Auction
	if currentAuction != nil {
		// Создаём копию текущего аукциона.
		copyAuction := *currentAuction
		copyAuction.Bids = append([]Bid(nil), currentAuction.Bids...)
		current = &copyAuction
	}

	// Копируем историю завершённых аукционов.
	history := append([]Auction(nil), completedAuctions...)

	auctionMu.Unlock()

	// Загружаем HTML-шаблон и передаём ему данные.
	tmpl := template.Must(template.ParseFiles("templates/index.html"))
	tmpl.Execute(w, PageData{
		Current: current,
		History: history,
	})
}

// Создание нового лота.
func createAuctionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Метод не поддерживается", http.StatusMethodNotAllowed)
		return
	}

	// Получаем название товара и начальную цену из формы.
	item := r.FormValue("item")
	price, err := strconv.Atoi(r.FormValue("price"))

	// Проверяем введённые данные.
	if item == "" || err != nil || price <= 0 {
		http.Error(w, "Проверьте название и начальную цену", http.StatusBadRequest)
		return
	}

	auctionMu.Lock()

	// Проверяем, существует ли уже текущий аукцион.
	if currentAuction != nil {
		auctionMu.Unlock()
		http.Error(w, "Сначала завершите текущий аукцион", http.StatusConflict)
		return
	}

	// Создаём новый лот в состоянии ожидания.
	currentAuction = &Auction{
		Item:         item,
		CurrentPrice: price,
		Status:       "waiting",
	}

	auctionMu.Unlock()

	// Возвращаем пользователя на главную страницу.
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Запуск торгов и таймера на 60 секунд.
func startAuctionHandler(w http.ResponseWriter, r *http.Request) {
	auctionMu.Lock()

	// Проверяем, можно ли начать торги.
	if currentAuction == nil || currentAuction.Status != "waiting" {
		auctionMu.Unlock()
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	// Меняем состояние аукциона и устанавливаем время окончания.
	currentAuction.Status = "active"
	currentAuction.Deadline = time.Now().Add(60 * time.Second)

	auction := currentAuction

	// Автоматическое завершение аукциона через 60 секунд.
	auctionTimer = time.AfterFunc(60*time.Second, func() {
		auctionMu.Lock()
		defer auctionMu.Unlock()

		if currentAuction == auction && currentAuction.Status == "active" {
			finishAuctionLocked()
		}
	})

	auctionMu.Unlock()

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Приём и проверка новой ставки.
func bidHandler(w http.ResponseWriter, r *http.Request) {
	// Получаем имя участника и сумму ставки.
	name := r.FormValue("name")
	price, err := strconv.Atoi(r.FormValue("price"))

	// Проверяем введённые данные.
	if name == "" || err != nil || price <= 0 {
		http.Error(w, "Проверьте имя и сумму ставки", http.StatusBadRequest)
		return
	}

	auctionMu.Lock()

	// Проверяем, идут ли сейчас торги.
	if currentAuction == nil || currentAuction.Status != "active" {
		auctionMu.Unlock()
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	// Проверяем, не закончилось ли время торгов.
	if time.Now().After(currentAuction.Deadline) {
		finishAuctionLocked()
		auctionMu.Unlock()
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	// Новая ставка должна быть выше текущей цены.
	if price <= currentAuction.CurrentPrice {
		auctionMu.Unlock()
		http.Error(w, "Ставка должна быть выше текущей цены", http.StatusBadRequest)
		return
	}

	// Обновляем цену, имя участника и историю ставок.
	currentAuction.CurrentPrice = price
	currentAuction.LastBidder = name
	currentAuction.Bids = append(currentAuction.Bids, Bid{
		Name:  name,
		Price: price,
	})

	auctionMu.Unlock()

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Ручное завершение торгов.
func finishAuctionHandler(w http.ResponseWriter, r *http.Request) {
	auctionMu.Lock()

	if currentAuction != nil && currentAuction.Status == "active" {
		finishAuctionLocked()
	}

	auctionMu.Unlock()

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Удаление текущего лота.
func deleteAuctionHandler(w http.ResponseWriter, r *http.Request) {
	auctionMu.Lock()

	// Останавливаем таймер, если он запущен.
	if auctionTimer != nil {
		auctionTimer.Stop()
		auctionTimer = nil
	}

	// Удаляем текущий аукцион.
	currentAuction = nil

	auctionMu.Unlock()

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// Завершение аукциона и перенос его в историю.
// Вызывается автоматически или при ручном завершении.
func finishAuctionLocked() {
	// Останавливаем таймер.
	if auctionTimer != nil {
		auctionTimer.Stop()
		auctionTimer = nil
	}

	// Меняем состояние аукциона.
	currentAuction.Status = "finished"

	// Сохраняем завершённый аукцион в истории.
	auction := *currentAuction
	auction.Bids = append([]Bid(nil), currentAuction.Bids...)

	completedAuctions = append(completedAuctions, auction)

	// Освобождаем место для следующего лота.
	currentAuction = nil
}
