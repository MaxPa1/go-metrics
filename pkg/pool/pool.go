// Package pool предоставляет типизированный пул объектов с методом Reset.
package pool

import "sync"

// Pool допускает одновременные вызовы Get и Put из нескольких горутин.
// После первого использования пул нельзя копировать.
type Pool[T interface{ Reset() }] struct {
	items sync.Pool
}

// New создаёт пул с фабрикой newObject, которая возвращает новый объект типа T.
func New[T interface{ Reset() }](newObject func() T) *Pool[T] {
	return &Pool[T]{items: sync.Pool{
		New: func() any { return newObject() },
	}}
}

// Get выдаёт свободный объект или вызывает фабрику для создания нового.
func (p *Pool[T]) Get() T {
	return p.items.Get().(T)
}

// Put вызывает Reset и возвращает объект в пул. После возврата объект и ссылки
// на его данные нельзя использовать до повторного получения через Get.
func (p *Pool[T]) Put(obj T) {
	obj.Reset()
	p.items.Put(obj)
}
