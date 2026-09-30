package main

// upload.go — сохранение и удаление загруженных изображений.

import (
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
)

const maxImageSize = 5 << 20 // 5 МБ на одну картинку

// allowedImageTypes — разрешённые форматы и расширение, с которым сохраняем файл.
var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var (
	errBadImage = errors.New("можно загружать только изображения JPEG, PNG, GIF или WebP")
	errTooLarge = errors.New("размер одного файла — не больше 5 МБ")
)

// saveImage проверяет загруженный файл и сохраняет его в uploads/.
// Возвращает новое имя файла.
//
// Как это работает:
//  1. Тип файла определяется по первым 512 байтам содержимого
//     (http.DetectContentType), а не по имени или заголовку браузера —
//     их легко подделать и выдать скрипт за картинку.
//  2. Имя файла генерируется случайно, исходное имя от пользователя
//     не используется, поэтому нельзя записать файл «../../что-то».
//  3. O_EXCL гарантирует, что существующий файл не будет перезаписан.
func saveImage(fh *multipart.FileHeader) (string, error) {
	if fh.Size > maxImageSize {
		return "", errTooLarge
	}
	src, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", errBadImage // пустой или нечитаемый файл
	}
	ext, ok := allowedImageTypes[http.DetectContentType(head[:n])]
	if !ok {
		return "", errBadImage
	}

	name, err := randomHex(16)
	if err != nil {
		return "", err
	}
	name += ext

	dst, err := os.OpenFile(filepath.Join(uploadDir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	// Записываем уже прочитанное начало файла, затем остаток.
	_, err = dst.Write(head[:n])
	if err == nil {
		_, err = io.Copy(dst, src)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		removeUpload(name) // не оставляем на диске недописанный файл
		return "", err
	}
	return name, nil
}

// removeUpload удаляет файл из uploads/. filepath.Base отбрасывает
// любые каталоги из имени, поэтому удалить что-то вне uploads/ нельзя.
func removeUpload(name string) {
	if name == "" {
		return
	}
	err := os.Remove(filepath.Join(uploadDir, filepath.Base(name)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("удаление файла %s: %v", name, err)
	}
}
